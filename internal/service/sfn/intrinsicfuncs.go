package sfn

import (
	"bytes"
	"crypto"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/google/uuid"
)

const (
	intrinsicFormat = "States.Format"

	// maxIntrinsicStringLength is the size Base64Encode, Base64Decode and Hash
	// accept.
	maxIntrinsicStringLength = 10000
	maxArrayRangeLength      = 1000
	anyNumberOfArgs          = -1
)

// intrinsicFunction is one function and the number of arguments it takes.
type intrinsicFunction struct {
	minArgs int
	maxArgs int
	invoke  func(args []any) (any, error)
}

// intrinsicFunctions is filled by init because invoke and the parser refer to
// each other.
var intrinsicFunctions map[string]intrinsicFunction

func init() {
	intrinsicFunctions = map[string]intrinsicFunction{
		intrinsicFormat:         {1, anyNumberOfArgs, intrinsicFormatString},
		"States.StringToJson":   {1, 1, intrinsicStringToJSON},
		"States.JsonToString":   {1, 1, func(args []any) (any, error) { return encodeCompact(args[0]) }},
		"States.Array":          {0, anyNumberOfArgs, func(args []any) (any, error) { return args, nil }},
		"States.ArrayPartition": {2, 2, intrinsicArrayPartition},
		"States.ArrayContains":  {2, 2, intrinsicArrayContains},
		"States.ArrayRange":     {3, 3, intrinsicArrayRange},
		"States.ArrayGetItem":   {2, 2, intrinsicArrayGetItem},
		"States.ArrayLength":    {1, 1, intrinsicArrayLength},
		"States.ArrayUnique":    {1, 1, intrinsicArrayUnique},
		"States.Base64Encode":   {1, 1, intrinsicBase64Encode},
		"States.Base64Decode":   {1, 1, intrinsicBase64Decode},
		"States.Hash":           {2, 2, intrinsicHash},
		"States.JsonMerge":      {3, 3, intrinsicJSONMerge},
		"States.MathRandom":     {2, 3, intrinsicMathRandom},
		"States.MathAdd":        {2, 2, intrinsicMathAdd},
		"States.StringSplit":    {2, 2, intrinsicStringSplit},
		"States.UUID":           {0, 0, func([]any) (any, error) { return uuid.NewString(), nil }},
	}
}

// encodeCompact is the JSON text of value, without the HTML escapes of
// json.Marshal.
func encodeCompact(value any) (string, error) {
	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return "", fmt.Errorf("encode JSON: %w", err)
	}

	return strings.TrimSuffix(out.String(), "\n"), nil
}

func stringArg(value any) (string, error) {
	s, ok := value.(string)
	if !ok {
		return "", errors.New("argument is not a string")
	}

	return s, nil
}

func arrayArg(value any) ([]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, errors.New("argument is not an array")
	}

	return list, nil
}

// integerArg rounds a number to the nearest integer, which must fit in 32 bits.
func integerArg(value any) (int, error) {
	number, ok := asNumber(value)
	if !ok {
		return 0, errors.New("argument is not a number")
	}

	f, _ := number.Float64()

	f = math.Round(f)
	if f < math.MinInt32 || f > math.MaxInt32 {
		return 0, errors.New("argument is out of the 32-bit range")
	}

	return int(f), nil
}

func integerArgs(args []any) ([]int, error) {
	numbers := make([]int, len(args))

	for i, arg := range args {
		var err error

		if numbers[i], err = integerArg(arg); err != nil {
			return nil, err
		}
	}

	return numbers, nil
}

// jsonEqual compares two decoded JSON values, numbers by their value.
func jsonEqual(a, b any) bool {
	if x, ok := asNumber(a); ok {
		y, ok := asNumber(b)

		return ok && x.Cmp(y) == 0
	}

	switch x := a.(type) {
	case []any:
		y, ok := b.([]any)

		return ok && slices.EqualFunc(x, y, jsonEqual)
	case map[string]any:
		y, ok := b.(map[string]any)

		return ok && maps.EqualFunc(x, y, jsonEqual)
	default:
		return a == b
	}
}

func intrinsicFormatString(args []any) (any, error) {
	template, escaped := args[0].(quotedString)
	if !escaped {
		s, err := stringArg(args[0])
		if err != nil {
			return nil, err
		}

		// A template read from the data has no escapes.
		template = quotedString(strings.ReplaceAll(s, `\`, `\\`))
	}

	values := args[1:]

	var out strings.Builder

	for i := 0; i < len(template); i++ {
		switch {
		case template[i] == '\\':
			i++
			out.WriteByte(template[i])
		case strings.HasPrefix(string(template[i:]), "{}"):
			if len(values) == 0 {
				return nil, errors.New("more placeholders than arguments")
			}

			value := values[0]
			if q, ok := value.(quotedString); ok {
				value = q.unescape()
			}

			text, err := naturalString(value)
			if err != nil {
				return nil, err
			}

			out.WriteString(text)

			values = values[1:]
			i++
		default:
			out.WriteByte(template[i])
		}
	}

	if len(values) != 0 {
		return nil, errors.New("more arguments than placeholders")
	}

	return out.String(), nil
}

func intrinsicStringToJSON(args []any) (any, error) {
	s, err := stringArg(args[0])
	if err != nil {
		return nil, err
	}

	var value any
	if err := decodeJSON([]byte(s), &value); err != nil {
		return nil, err
	}

	return value, nil
}

func intrinsicArrayPartition(args []any) (any, error) {
	list, err := arrayArg(args[0])
	if err != nil {
		return nil, err
	}

	size, err := integerArg(args[1])
	if err != nil {
		return nil, err
	}

	if size <= 0 {
		return nil, errors.New("chunk size must be positive")
	}

	chunks := []any{}
	for chunk := range slices.Chunk(list, size) {
		chunks = append(chunks, chunk)
	}

	return chunks, nil
}

func intrinsicArrayContains(args []any) (any, error) {
	list, err := arrayArg(args[0])
	if err != nil {
		return nil, err
	}

	return slices.ContainsFunc(list, func(item any) bool { return jsonEqual(item, args[1]) }), nil
}

func intrinsicArrayRange(args []any) (any, error) {
	numbers, err := integerArgs(args)
	if err != nil {
		return nil, err
	}

	first, last, step := numbers[0], numbers[1], numbers[2]
	if step == 0 {
		return nil, errors.New("the increment must not be zero")
	}

	values := []any{}

	for n := first; step > 0 && n <= last || step < 0 && n >= last; n += step {
		if len(values) == maxArrayRangeLength {
			return nil, fmt.Errorf("more than %d elements", maxArrayRangeLength)
		}

		values = append(values, n)
	}

	return values, nil
}

func intrinsicArrayGetItem(args []any) (any, error) {
	list, err := arrayArg(args[0])
	if err != nil {
		return nil, err
	}

	index, err := integerArg(args[1])
	if err != nil {
		return nil, err
	}

	if index < 0 || index >= len(list) {
		return nil, fmt.Errorf("no element %d", index)
	}

	return list[index], nil
}

func intrinsicArrayLength(args []any) (any, error) {
	list, err := arrayArg(args[0])
	if err != nil {
		return nil, err
	}

	return len(list), nil
}

func intrinsicArrayUnique(args []any) (any, error) {
	list, err := arrayArg(args[0])
	if err != nil {
		return nil, err
	}

	unique := []any{}

	for _, item := range list {
		if !slices.ContainsFunc(unique, func(seen any) bool { return jsonEqual(seen, item) }) {
			unique = append(unique, item)
		}
	}

	return unique, nil
}

// boundedStringArg is a string of at most maxIntrinsicStringLength characters.
func boundedStringArg(value any) (string, error) {
	s, err := stringArg(value)
	if err != nil {
		return "", err
	}

	if len([]rune(s)) > maxIntrinsicStringLength {
		return "", fmt.Errorf("more than %d characters", maxIntrinsicStringLength)
	}

	return s, nil
}

func intrinsicBase64Encode(args []any) (any, error) {
	s, err := boundedStringArg(args[0])
	if err != nil {
		return nil, err
	}

	return base64.StdEncoding.EncodeToString([]byte(s)), nil
}

func intrinsicBase64Decode(args []any) (any, error) {
	s, err := boundedStringArg(args[0])
	if err != nil {
		return nil, err
	}

	decoded, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("decode Base64: %w", err)
	}

	return string(decoded), nil
}

// intrinsicHash digests the data with the named algorithm. AWS defines MD5 and
// SHA-1 among them, so the weak hashes cannot be avoided. Every algorithm is
// requested through crypto.Hash, and net/http links the packages that register
// them, such as crypto/md5 and crypto/sha1, through crypto/tls.
func intrinsicHash(args []any) (any, error) {
	data, isString := args[0].(string)
	if !isString {
		var err error
		if data, err = encodeCompact(args[0]); err != nil {
			return nil, err
		}
	}

	if _, err := boundedStringArg(data); err != nil {
		return nil, err
	}

	algorithms := map[string]crypto.Hash{
		"MD5": crypto.MD5, "SHA-1": crypto.SHA1,
		"SHA-256": crypto.SHA256, "SHA-384": crypto.SHA384, "SHA-512": crypto.SHA512,
	}

	name, _ := args[1].(string)

	algorithm, ok := algorithms[name]
	if !ok || !algorithm.Available() {
		return nil, fmt.Errorf("unsupported hashing algorithm %q", name)
	}

	digest := algorithm.New()
	digest.Write([]byte(data))

	return fmt.Sprintf("%x", digest.Sum(nil)), nil
}

func intrinsicJSONMerge(args []any) (any, error) {
	first, isFirst := args[0].(map[string]any)
	second, isSecond := args[1].(map[string]any)

	if !isFirst || !isSecond {
		return nil, errors.New("only objects can be merged")
	}

	if deep, ok := args[2].(bool); !ok || deep {
		return nil, errors.New("only the shallow merge, false, is supported")
	}

	merged := maps.Clone(first)
	maps.Copy(merged, second)

	return merged, nil
}

// intrinsicMathRandom picks an integer from start up to, not including, end. A
// seed gives the same one every time, though not the one AWS would give.
func intrinsicMathRandom(args []any) (any, error) {
	numbers, err := integerArgs(args)
	if err != nil {
		return nil, err
	}

	start, end := numbers[0], numbers[1]
	if start >= end {
		return nil, errors.New("start must be less than end")
	}

	width := int64(end) - int64(start)

	if len(numbers) == 3 {
		sum := sha256.Sum256(fmt.Appendf(nil, "%d", numbers))

		offset := new(big.Int).Mod(new(big.Int).SetBytes(sum[:]), big.NewInt(width))

		return start + int(offset.Int64()), nil
	}

	offset, err := rand.Int(rand.Reader, big.NewInt(width))
	if err != nil {
		return nil, fmt.Errorf("random number: %w", err)
	}

	return start + int(offset.Int64()), nil
}

func intrinsicMathAdd(args []any) (any, error) {
	numbers, err := integerArgs(args)
	if err != nil {
		return nil, err
	}

	return numbers[0] + numbers[1], nil
}

// intrinsicStringSplit splits at every character of the delimiter, leaving out
// the empty parts.
func intrinsicStringSplit(args []any) (any, error) {
	s, err := stringArg(args[0])
	if err != nil {
		return nil, err
	}

	delimiters, err := stringArg(args[1])
	if err != nil {
		return nil, err
	}

	parts := []any{}
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune(delimiters, r) }) {
		parts = append(parts, part)
	}

	return parts, nil
}
