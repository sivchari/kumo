package streams

import "strings"

// itemSize returns the bytes DynamoDB counts for the attributes of an item: the
// name and the value of each.
func itemSize(item map[string]AttributeValue) int64 {
	var size int64

	for name := range item {
		value := item[name]
		size += int64(len(name)) + valueSize(&value)
	}

	return size
}

// valueSize returns the bytes DynamoDB counts for an attribute value.
func valueSize(v *AttributeValue) int64 {
	switch {
	case v.S != nil:
		return int64(len(*v.S))
	case v.N != nil:
		return numberSize(*v.N)
	case v.B != nil:
		return int64(len(v.B))
	case v.BOOL != nil, v.NULL != nil:
		return 1
	case v.M != nil, v.L != nil:
		return documentSize(v)
	default:
		return setSize(v)
	}
}

// numberSize counts a byte for every two significant digits, and one more.
func numberSize(n string) int64 {
	mantissa, _, _ := strings.Cut(strings.ToLower(n), "e")
	digits := strings.Trim(strings.NewReplacer("-", "", "+", "", ".", "").Replace(mantissa), "0")

	return int64((len(digits)+1)/2) + 1
}

// documentSize counts a list or map as 3 bytes, and a byte for each element in
// addition to the element.
func documentSize(v *AttributeValue) int64 {
	size := int64(3)

	for name, element := range v.M {
		size += 1 + int64(len(name)) + valueSize(element)
	}

	for _, element := range v.L {
		size += 1 + valueSize(element)
	}

	return size
}

// setSize adds up the elements of a string, number or binary set.
func setSize(v *AttributeValue) int64 {
	var size int64

	for _, s := range v.SS {
		size += int64(len(s))
	}

	for _, n := range v.NS {
		size += numberSize(n)
	}

	for _, b := range v.BS {
		size += int64(len(b))
	}

	return size
}
