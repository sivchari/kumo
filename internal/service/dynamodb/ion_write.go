package dynamodb

import (
	"encoding/base64"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	ionVersionMarker = "$ion_1_0"

	// Annotations DynamoDB puts on an Ion list to mark it as a set.
	ionAnnotationStringSet = "$dynamodb_SS"
	ionAnnotationNumberSet = "$dynamodb_NS"
	ionAnnotationBinarySet = "$dynamodb_BS"

	ionNull  = "null"
	ionTrue  = "true"
	ionFalse = "false"

	asciiControlLimit = 0x20
	asciiDelete       = 0x7f
)

// ionNumberReplacer rewrites a DynamoDB number in Ion decimal notation, whose
// exponent marker is d.
var ionNumberReplacer = strings.NewReplacer("E+", "d", "e+", "d", "E", "d", "e", "d")

// appendIonItem appends one export line: an Ion version marker followed by the
// item wrapped as {Item:{...}}, ending in a newline.
func appendIonItem(buf []byte, item Item) []byte {
	attrs := make(map[string]*AttributeValue, len(item))

	for name := range item {
		av := item[name]
		attrs[name] = &av
	}

	buf = append(buf, ionVersionMarker+" {Item:"...)
	buf = appendIonStruct(buf, attrs)
	buf = append(buf, '}', '\n')

	return buf
}

// appendIonStruct appends attributes as an Ion struct with its fields in name
// order, so an export is reproducible.
func appendIonStruct(buf []byte, attrs map[string]*AttributeValue) []byte {
	names := make([]string, 0, len(attrs))
	for name := range attrs {
		names = append(names, name)
	}

	sort.Strings(names)

	buf = append(buf, '{')

	for i, name := range names {
		if i > 0 {
			buf = append(buf, ',')
		}

		buf = appendIonSymbol(buf, name)
		buf = append(buf, ':')

		if attrs[name] == nil {
			buf = append(buf, ionNull...)

			continue
		}

		buf = appendIonValue(buf, attrs[name])
	}

	return append(buf, '}')
}

// appendIonValue appends an attribute value in the Ion text DynamoDB exports.
func appendIonValue(buf []byte, av *AttributeValue) []byte {
	switch {
	case av.S != nil:
		return appendIonQuoted(buf, *av.S, '"')
	case av.N != nil:
		return append(buf, ionNumberReplacer.Replace(ionDecimal(*av.N))...)
	case av.B != nil:
		return appendIonBlob(buf, av.B)
	case av.SS != nil:
		return appendIonStringSet(buf, av.SS)
	case av.NS != nil:
		return appendIonNumberSet(buf, av.NS)
	case av.BS != nil:
		return appendIonBinarySet(buf, av.BS)
	case av.M != nil:
		return appendIonStruct(buf, av.M)
	case av.L != nil:
		return appendIonList(buf, av.L)
	case av.BOOL != nil:
		return appendIonBool(buf, *av.BOOL)
	default:
		return append(buf, ionNull...)
	}
}

// ionDecimal makes a DynamoDB number a valid Ion decimal: Ion reads a number
// with neither a decimal point nor an exponent as an integer.
func ionDecimal(n string) string {
	if strings.ContainsAny(n, ".eE") {
		return n
	}

	return n + "."
}

func appendIonBool(buf []byte, value bool) []byte {
	if value {
		return append(buf, ionTrue...)
	}

	return append(buf, ionFalse...)
}

func appendIonBlob(buf, data []byte) []byte {
	buf = append(buf, '{', '{')
	buf = base64.StdEncoding.AppendEncode(buf, data)

	return append(buf, '}', '}')
}

func appendIonList(buf []byte, values []*AttributeValue) []byte {
	buf = append(buf, '[')

	for i, v := range values {
		if i > 0 {
			buf = append(buf, ',')
		}

		if v == nil {
			buf = append(buf, ionNull...)

			continue
		}

		buf = appendIonValue(buf, v)
	}

	return append(buf, ']')
}

func appendIonStringSet(buf []byte, values []string) []byte {
	buf = append(buf, ionAnnotationStringSet+"::["...)

	for i, v := range values {
		if i > 0 {
			buf = append(buf, ',')
		}

		buf = appendIonQuoted(buf, v, '"')
	}

	return append(buf, ']')
}

func appendIonNumberSet(buf []byte, values []string) []byte {
	buf = append(buf, ionAnnotationNumberSet+"::["...)

	for i, v := range values {
		if i > 0 {
			buf = append(buf, ',')
		}

		buf = append(buf, ionNumberReplacer.Replace(ionDecimal(v))...)
	}

	return append(buf, ']')
}

func appendIonBinarySet(buf []byte, values [][]byte) []byte {
	buf = append(buf, ionAnnotationBinarySet+"::["...)

	for i, v := range values {
		if i > 0 {
			buf = append(buf, ',')
		}

		buf = appendIonBlob(buf, v)
	}

	return append(buf, ']')
}

// appendIonSymbol appends a field name, quoting it unless it is a plain
// identifier that Ion does not read as a keyword.
func appendIonSymbol(buf []byte, name string) []byte {
	if isIonIdentifier(name) {
		return append(buf, name...)
	}

	return appendIonQuoted(buf, name, '\'')
}

func isIonIdentifier(name string) bool {
	switch name {
	case "", ionNull, ionTrue, ionFalse, "nan":
		return false
	}

	for i := range len(name) {
		c := name[i]

		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c == '_', c == '$':
		case c >= '0' && c <= '9' && i > 0:
		default:
			return false
		}
	}

	return true
}

// appendIonQuoted appends s between quote characters, escaping what Ion text
// does not allow unescaped.
func appendIonQuoted(buf []byte, s string, quote byte) []byte {
	const hexDigits = "0123456789abcdef"

	buf = append(buf, quote)

	for _, r := range s {
		switch {
		case r == rune(quote):
			buf = append(buf, '\\', quote)
		case r == '\\':
			buf = append(buf, '\\', '\\')
		case r == '\n':
			buf = append(buf, '\\', 'n')
		case r == '\r':
			buf = append(buf, '\\', 'r')
		case r == '\t':
			buf = append(buf, '\\', 't')
		case r < asciiControlLimit || r == asciiDelete:
			buf = append(buf, '\\', 'x', hexDigits[r>>4], hexDigits[r&0xf])
		case r == utf8.RuneError:
			buf = append(buf, "\\ufffd"...)
		default:
			buf = utf8.AppendRune(buf, r)
		}
	}

	return append(buf, quote)
}
