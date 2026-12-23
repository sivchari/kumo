package autoscaling

import (
	"cmp"
	"math"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"
)

// listMember is the key segment that precedes the index of a list member in
// the Query protocol.
const listMember = "member"

// formNode is one segment of the dotted keys of a Query form.
type formNode struct {
	value    string
	children map[string]*formNode
}

// decodeForm fills dst, a pointer to a struct, from a Query protocol form.
// Members match fields by name, ignoring case; unknown members are ignored.
func decodeForm(form url.Values, dst any) error {
	root := &formNode{}

	for key, values := range form {
		if key == "Action" || key == "Version" || len(values) == 0 {
			continue
		}

		node := root
		for segment := range strings.SplitSeq(key, ".") {
			node = node.child(segment)
		}

		node.value = values[0]
	}

	return root.decode(reflect.ValueOf(dst).Elem(), "")
}

// child returns the child of n under the segment, creating it if needed.
// Segments differ only in case between a member and a field, so they are
// stored lowercased.
func (n *formNode) child(segment string) *formNode {
	if n.children == nil {
		n.children = make(map[string]*formNode)
	}

	key := strings.ToLower(segment)

	next, ok := n.children[key]
	if !ok {
		next = &formNode{}
		n.children[key] = next
	}

	return next
}

// decode stores the node in v; name is the member, for error messages.
func (n *formNode) decode(v reflect.Value, name string) error {
	if v.Type() == reflect.TypeFor[time.Time]() {
		return n.decodeTime(v, name)
	}

	kind := v.Kind()
	if kind == reflect.Pointer {
		v.Set(reflect.New(v.Type().Elem()))

		return n.decode(v.Elem(), name)
	}

	if kind == reflect.Struct {
		return n.decodeStruct(v)
	}

	if kind == reflect.Slice {
		return n.decodeList(v, name)
	}

	return n.decodeScalar(v, name)
}

func (n *formNode) decodeStruct(v reflect.Value) error {
	for i := range v.NumField() {
		field := v.Type().Field(i)

		if field.Anonymous {
			if err := n.decodeStruct(v.Field(i)); err != nil {
				return err
			}

			continue
		}

		child, ok := n.children[strings.ToLower(field.Name)]
		if !ok || !field.IsExported() {
			continue
		}

		if err := child.decode(v.Field(i), field.Name); err != nil {
			return err
		}
	}

	return nil
}

// decodeList decodes "member.N" children in index order. A list sent empty
// decodes into an empty, non-nil slice.
func (n *formNode) decodeList(v reflect.Value, name string) error {
	var indices []int

	members := map[int]*formNode{}

	if list, ok := n.children[listMember]; ok {
		for key, child := range list.children {
			index, err := strconv.Atoi(key)
			if err != nil {
				return invalidMember(name)
			}

			indices = append(indices, index)
			members[index] = child
		}
	}

	slices.SortFunc(indices, cmp.Compare[int])

	out := reflect.MakeSlice(v.Type(), len(indices), len(indices))

	for i, index := range indices {
		if err := members[index].decode(out.Index(i), name); err != nil {
			return err
		}
	}

	v.Set(out)

	return nil
}

// decodeTime stores the node in v as a UTC time.
func (n *formNode) decodeTime(v reflect.Value, name string) error {
	t, err := time.Parse(time.RFC3339, n.value)
	if err != nil {
		return invalidMember(name)
	}

	// An offset can carry a four-digit year out of the years JSON can hold, so
	// the year is checked in UTC, as it is stored.
	t = t.UTC()
	if t.Year() < 0 || t.Year() > 9999 {
		return invalidMember(name)
	}

	v.Set(reflect.ValueOf(t))

	return nil
}

func (n *formNode) decodeScalar(v reflect.Value, name string) error {
	var err error

	switch kind := v.Kind(); {
	case kind == reflect.String:
		v.SetString(n.value)
	case kind == reflect.Bool:
		var b bool

		b, err = strconv.ParseBool(n.value)
		v.SetBool(b)
	case v.CanInt():
		var i int64

		i, err = strconv.ParseInt(n.value, 10, 32)
		v.SetInt(i)
	case v.CanFloat():
		var f float64

		f, err = strconv.ParseFloat(n.value, 64)
		// NaN and the infinities cannot be encoded, to store or to answer.
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return invalidMember(name)
		}

		v.SetFloat(f)
	default:
		return invalidMember(name)
	}

	if err != nil {
		return invalidMember(name)
	}

	return nil
}

func invalidMember(name string) error {
	return validationError("Invalid value for parameter %s", name)
}
