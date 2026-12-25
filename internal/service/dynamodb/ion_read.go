package dynamodb

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	// maxIonDepth bounds how deeply values nest, so a hostile line cannot
	// exhaust the stack.
	maxIonDepth = 64

	ionItemField = "Item"

	hexBase       = 16
	decimalDigits = 10
	binaryBase    = 2
	hexEscapeLen  = 2
	uniEscapeLen  = 4
	uniEscapeLong = 8
	// timestampYearDigits is how many digits open an Ion timestamp.
	timestampYearDigits = 4
)

// ionSimpleEscapes maps the character after a backslash to what it stands for,
// for the escapes that name one byte.
var ionSimpleEscapes = map[byte]byte{
	'n': '\n', 'r': '\r', 't': '\t', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v',
	'0': 0, '\\': '\\', '\'': '\'', '"': '"', '?': '?', '/': '/',
}

// ionParser reads the subset of Ion text that DynamoDB exports and imports:
// the version marker, structs, lists, strings, symbols, decimals, blobs,
// booleans, nulls and annotations. Timestamps, s-expressions, clobs and long
// strings have no DynamoDB counterpart and are rejected.
type ionParser struct {
	src   []byte
	pos   int
	depth int
}

// parseIonItem reads one line of an Ion export, "$ion_1_0 {Item:{...}}", and
// returns the item it carries.
func parseIonItem(line []byte) (Item, error) {
	p := &ionParser{src: line}

	var top *AttributeValue

	for {
		if err := p.skipSpace(); err != nil {
			return nil, err
		}

		if p.pos >= len(p.src) {
			break
		}

		av, err := p.value()
		if err != nil {
			return nil, err
		}

		if top == nil && av.S != nil && *av.S == ionVersionMarker {
			continue
		}

		if top != nil {
			return nil, p.errorf("more than one value on a line")
		}

		top = &av
	}

	if top == nil || top.M == nil {
		return nil, p.errorf("a line must hold a struct")
	}

	wrapped, ok := top.M[ionItemField]
	if !ok || wrapped == nil || wrapped.M == nil {
		return nil, p.errorf("the struct has no %s struct", ionItemField)
	}

	item := make(Item, len(wrapped.M))
	for name, av := range wrapped.M {
		item[name] = *av
	}

	return item, nil
}

func (p *ionParser) errorf(format string, args ...any) error {
	return fmt.Errorf("invalid Ion at offset %d: %s", p.pos, fmt.Sprintf(format, args...))
}

// skipSpace skips whitespace and comments.
func (p *ionParser) skipSpace() error {
	for p.pos < len(p.src) {
		switch c := p.src[p.pos]; {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			p.pos++
		case c == '/' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '/':
			end := bytes.IndexByte(p.src[p.pos:], '\n')
			if end < 0 {
				p.pos = len(p.src)

				return nil
			}

			p.pos += end + 1
		case c == '/' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '*':
			end := bytes.Index(p.src[p.pos+2:], []byte("*/"))
			if end < 0 {
				return p.errorf("unterminated comment")
			}

			p.pos += len("/*") + end + len("*/")
		default:
			return nil
		}
	}

	return nil
}

func (p *ionParser) peek() byte {
	if p.pos < len(p.src) {
		return p.src[p.pos]
	}

	return 0
}

func (p *ionParser) hasPrefix(s string) bool {
	return bytes.HasPrefix(p.src[p.pos:], []byte(s))
}

// value reads an annotated value.
func (p *ionParser) value() (AttributeValue, error) {
	annotations, err := p.annotations()
	if err != nil {
		return AttributeValue{}, err
	}

	av, err := p.bareValue()
	if err != nil {
		return AttributeValue{}, err
	}

	return applyIonAnnotations(&av, annotations)
}

// annotations reads the "name::" prefixes of a value.
func (p *ionParser) annotations() ([]string, error) {
	var names []string

	for {
		if err := p.skipSpace(); err != nil {
			return nil, err
		}

		start := p.pos

		name, ok := p.symbolToken()
		if !ok {
			return names, nil
		}

		if err := p.skipSpace(); err != nil {
			return nil, err
		}

		if !p.hasPrefix("::") {
			p.pos = start

			return names, nil
		}

		p.pos += len("::")

		names = append(names, name)
	}
}

// symbolToken reads an identifier or a quoted symbol, reporting false and
// consuming nothing when the input does not start with one.
func (p *ionParser) symbolToken() (string, bool) {
	switch c := p.peek(); {
	case c == '\'' && !p.hasPrefix("'''"):
		s, err := p.quoted('\'')
		if err != nil {
			return "", false
		}

		return s, true
	case isIonIdentifierStart(c):
		return p.identifier(), true
	default:
		return "", false
	}
}

func isIonIdentifierStart(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '_' || c == '$'
}

func isIonIdentifierPart(c byte) bool {
	return isIonIdentifierStart(c) || c >= '0' && c <= '9'
}

func (p *ionParser) identifier() string {
	start := p.pos

	for p.pos < len(p.src) && isIonIdentifierPart(p.src[p.pos]) {
		p.pos++
	}

	return string(p.src[start:p.pos])
}

// bareValue reads a value without its annotations.
func (p *ionParser) bareValue() (AttributeValue, error) {
	if err := p.skipSpace(); err != nil {
		return AttributeValue{}, err
	}

	switch c := p.peek(); {
	case c == '{':
		return p.structOrBlob()
	case c == '[':
		return p.list()
	case c == '(':
		return AttributeValue{}, p.errorf("s-expressions are not supported")
	case c == '"':
		s, err := p.quoted('"')
		if err != nil {
			return AttributeValue{}, err
		}

		return AttributeValue{S: &s}, nil
	case c == '\'':
		if p.hasPrefix("'''") {
			return AttributeValue{}, p.errorf("long strings are not supported")
		}

		s, err := p.quoted('\'')
		if err != nil {
			return AttributeValue{}, err
		}

		return AttributeValue{S: &s}, nil
	case c >= '0' && c <= '9', c == '-', c == '+':
		return p.number()
	case isIonIdentifierStart(c):
		return p.keywordOrSymbol()
	default:
		return AttributeValue{}, p.errorf("unexpected %q", c)
	}
}

// keywordOrSymbol reads null, true, false, or a bare symbol, which is a string
// to DynamoDB.
func (p *ionParser) keywordOrSymbol() (AttributeValue, error) {
	start := p.pos
	word := p.identifier()

	if word == ionNull && p.peek() == '.' {
		// A typed null such as null.string.
		p.pos++
		_ = p.identifier()
	}

	switch word {
	case ionNull:
		null := true

		return AttributeValue{NULL: &null}, nil
	case ionTrue, ionFalse:
		value := word == ionTrue

		return AttributeValue{BOOL: &value}, nil
	case "nan":
		p.pos = start

		return AttributeValue{}, p.errorf("nan is not a DynamoDB number")
	default:
		return AttributeValue{S: &word}, nil
	}
}

// structOrBlob reads a struct, or a blob when the brace is doubled.
func (p *ionParser) structOrBlob() (AttributeValue, error) {
	if p.hasPrefix("{{") {
		return p.blob()
	}

	p.depth++
	if p.depth > maxIonDepth {
		return AttributeValue{}, p.errorf("nesting is deeper than %d levels", maxIonDepth)
	}

	defer func() { p.depth-- }()

	p.pos++ // {

	fields := map[string]*AttributeValue{}

	for {
		if err := p.skipSpace(); err != nil {
			return AttributeValue{}, err
		}

		if p.peek() == '}' {
			p.pos++

			return AttributeValue{M: fields}, nil
		}

		name, err := p.fieldName()
		if err != nil {
			return AttributeValue{}, err
		}

		if err := p.skipSpace(); err != nil {
			return AttributeValue{}, err
		}

		if p.peek() != ':' {
			return AttributeValue{}, p.errorf("expected ':' after field %q", name)
		}

		p.pos++

		av, err := p.value()
		if err != nil {
			return AttributeValue{}, err
		}

		fields[name] = &av

		if err := p.skipSeparator('}'); err != nil {
			return AttributeValue{}, err
		}
	}
}

func (p *ionParser) fieldName() (string, error) {
	if p.peek() == '"' {
		return p.quoted('"')
	}

	if name, ok := p.symbolToken(); ok {
		return name, nil
	}

	return "", p.errorf("expected a field name")
}

// skipSeparator consumes the comma after a member, or accepts the closing
// delimiter.
func (p *ionParser) skipSeparator(closing byte) error {
	if err := p.skipSpace(); err != nil {
		return err
	}

	switch p.peek() {
	case ',':
		p.pos++

		return nil
	case closing:
		return nil
	default:
		return p.errorf("expected ',' or %q", closing)
	}
}

func (p *ionParser) list() (AttributeValue, error) {
	p.depth++
	if p.depth > maxIonDepth {
		return AttributeValue{}, p.errorf("nesting is deeper than %d levels", maxIonDepth)
	}

	defer func() { p.depth-- }()

	p.pos++ // [

	elements := []*AttributeValue{}

	for {
		if err := p.skipSpace(); err != nil {
			return AttributeValue{}, err
		}

		if p.peek() == ']' {
			p.pos++

			return AttributeValue{L: elements}, nil
		}

		av, err := p.value()
		if err != nil {
			return AttributeValue{}, err
		}

		elements = append(elements, &av)

		if err := p.skipSeparator(']'); err != nil {
			return AttributeValue{}, err
		}
	}
}

// blob reads {{base64}}.
func (p *ionParser) blob() (AttributeValue, error) {
	start := p.pos + len("{{")

	end := bytes.Index(p.src[start:], []byte("}}"))
	if end < 0 {
		return AttributeValue{}, p.errorf("unterminated blob")
	}

	body := bytes.TrimSpace(p.src[start : start+end])
	if bytes.HasPrefix(body, []byte("\"")) || bytes.HasPrefix(body, []byte("'")) {
		return AttributeValue{}, p.errorf("clobs are not supported")
	}

	decoded, err := base64.StdEncoding.DecodeString(string(bytes.Join(bytes.Fields(body), nil)))
	if err != nil {
		return AttributeValue{}, p.errorf("invalid blob: %v", err)
	}

	if decoded == nil {
		decoded = []byte{}
	}

	p.pos = start + end + len("}}")

	return AttributeValue{B: decoded}, nil
}

// number reads an Ion int, decimal or float as a DynamoDB number.
func (p *ionParser) number() (AttributeValue, error) {
	start := p.pos

	for p.pos < len(p.src) && isIonNumberChar(p.src[p.pos]) {
		p.pos++
	}

	token := string(p.src[start:p.pos])

	if looksLikeIonTimestamp(token) {
		p.pos = start

		return AttributeValue{}, p.errorf("timestamps are not supported")
	}

	n, err := ionNumberToDynamoDB(token)
	if err != nil {
		p.pos = start

		return AttributeValue{}, p.errorf("%v", err)
	}

	return AttributeValue{N: &n}, nil
}

func isIonNumberChar(c byte) bool {
	return isIonIdentifierPart(c) || c == '.' || c == '+' || c == '-'
}

// looksLikeIonTimestamp reports whether a token opens with the year and
// separator of an Ion timestamp.
func looksLikeIonTimestamp(token string) bool {
	if len(token) <= timestampYearDigits {
		return false
	}

	for i := range timestampYearDigits {
		if token[i] < '0' || token[i] > '9' {
			return false
		}
	}

	return token[timestampYearDigits] == '-' || token[timestampYearDigits] == 'T'
}

// ionNumberToDynamoDB converts the text of an Ion number to the canonical text
// DynamoDB stores, rejecting values DynamoDB cannot hold.
func ionNumberToDynamoDB(token string) (string, error) {
	text := strings.ReplaceAll(token, "_", "")

	sign := ""
	if rest, ok := strings.CutPrefix(text, "-"); ok {
		sign, text = "-", rest
	} else {
		text = strings.TrimPrefix(text, "+")
	}

	lower := strings.ToLower(text)

	switch {
	case strings.HasPrefix(lower, "0x"):
		return ionIntegerToDynamoDB(sign, lower[2:], hexBase)
	case strings.HasPrefix(lower, "0b"):
		return ionIntegerToDynamoDB(sign, lower[2:], binaryBase)
	}

	mantissa, exponent, _ := strings.Cut(strings.NewReplacer("d", "e").Replace(lower), "e")

	mantissa = strings.TrimSuffix(mantissa, ".")
	if mantissa == "" || strings.HasPrefix(mantissa, ".") {
		return "", fmt.Errorf("%q is not a DynamoDB number", token)
	}

	normalized := sign + mantissa
	if exponent != "" {
		normalized += "e" + exponent
	}

	r, ok := parseNumber(normalized)
	if !ok {
		return "", fmt.Errorf("%q is not a DynamoDB number", token)
	}

	return formatNumber(r), nil
}

func ionIntegerToDynamoDB(sign, digits string, base int) (string, error) {
	n, ok := new(big.Int).SetString(digits, base)
	if !ok {
		return "", fmt.Errorf("%q is not a DynamoDB number", sign+digits)
	}

	text := sign + n.String()

	r, ok := parseNumber(text)
	if !ok {
		return "", fmt.Errorf("%q is not a DynamoDB number", text)
	}

	return formatNumber(r), nil
}

// quoted reads a string or quoted symbol, resolving escapes.
func (p *ionParser) quoted(quote byte) (string, error) {
	p.pos++ // opening quote

	var out []byte

	for p.pos < len(p.src) {
		c := p.src[p.pos]

		switch c {
		case quote:
			p.pos++

			return string(out), nil
		case '\\':
			p.pos++

			var err error
			if out, err = p.appendEscape(out); err != nil {
				return "", err
			}
		default:
			out = append(out, c)
			p.pos++
		}
	}

	return "", p.errorf("unterminated string")
}

// appendEscape resolves the escape sequence after a backslash.
func (p *ionParser) appendEscape(out []byte) ([]byte, error) {
	if p.pos >= len(p.src) {
		return nil, p.errorf("unterminated escape")
	}

	c := p.src[p.pos]
	p.pos++

	if r, ok := ionSimpleEscapes[c]; ok {
		return append(out, r), nil
	}

	switch c {
	case '\n':
		return out, nil
	case 'x':
		return p.appendHexEscape(out, hexEscapeLen)
	case 'u':
		return p.appendHexEscape(out, uniEscapeLen)
	case 'U':
		return p.appendHexEscape(out, uniEscapeLong)
	default:
		return nil, p.errorf("unknown escape \\%c", c)
	}
}

func (p *ionParser) appendHexEscape(out []byte, digits int) ([]byte, error) {
	if p.pos+digits > len(p.src) {
		return nil, p.errorf("truncated escape")
	}

	var r rune

	for _, c := range p.src[p.pos : p.pos+digits] {
		d, ok := hexDigit(c)
		if !ok || r > utf8.MaxRune/hexBase {
			return nil, p.errorf("invalid escape")
		}

		r = r*hexBase + d
	}

	if !utf8.ValidRune(r) {
		return nil, p.errorf("invalid escape")
	}

	p.pos += digits

	return utf8.AppendRune(out, r), nil
}

// hexDigit returns the value of a hexadecimal digit.
func hexDigit(c byte) (rune, bool) {
	switch {
	case c >= '0' && c <= '9':
		return rune(c - '0'), true
	case c >= 'a' && c <= 'f':
		return rune(c-'a') + decimalDigits, true
	case c >= 'A' && c <= 'F':
		return rune(c-'A') + decimalDigits, true
	default:
		return 0, false
	}
}

// applyIonAnnotations turns a list annotated as a DynamoDB set into a set and
// ignores every other annotation.
func applyIonAnnotations(av *AttributeValue, annotations []string) (AttributeValue, error) {
	for _, annotation := range annotations {
		switch annotation {
		case ionAnnotationStringSet, ionAnnotationNumberSet, ionAnnotationBinarySet:
			return ionSet(av, annotation)
		}
	}

	return *av, nil
}

func ionSet(av *AttributeValue, annotation string) (AttributeValue, error) {
	if len(av.L) == 0 {
		return AttributeValue{}, fmt.Errorf("%s must annotate a non-empty list", annotation)
	}

	var set AttributeValue

	for _, element := range av.L {
		switch {
		case annotation == ionAnnotationStringSet && element.S != nil:
			set.SS = append(set.SS, *element.S)
		case annotation == ionAnnotationNumberSet && element.N != nil:
			set.NS = append(set.NS, *element.N)
		case annotation == ionAnnotationBinarySet && element.B != nil:
			set.BS = append(set.BS, element.B)
		default:
			return AttributeValue{}, fmt.Errorf("%s holds an element of the wrong type", annotation)
		}
	}

	// The numbers are canonical, so equal values are equal strings.
	if len(uniqueNumbers(slices.Clone(set.NS))) != len(set.NS) {
		return AttributeValue{}, newValidationException(msgRepeatedNumber)
	}

	return set, nil
}
