package apigateway

import (
	"slices"
	"strconv"
	"strings"
)

// Patch operations kumo applies.
// https://docs.aws.amazon.com/apigateway/latest/api/patch-operations.html
const (
	opAdd     = "add"
	opRemove  = "remove"
	opReplace = "replace"
)

// PatchOperation is one change of an Update request.
type PatchOperation struct {
	Op    string `json:"op"`
	Path  string `json:"path"`
	Value string `json:"value"`
	From  string `json:"from"`
}

// PatchRequest represents the body of an Update request.
type PatchRequest struct {
	PatchOperations []PatchOperation `json:"patchOperations"`
}

// segments returns the parts of the operation's path, unescaped as a JSON
// pointer.
func (op PatchOperation) segments() []string {
	parts := strings.Split(strings.TrimPrefix(op.Path, "/"), "/")
	unescape := strings.NewReplacer("~1", "/", "~0", "~")

	for i := range parts {
		parts[i] = unescape.Replace(parts[i])
	}

	return parts
}

// entryOf returns the member and the key of an operation on an entry of a map,
// such as /responseTemplates/application~1json.
func (op PatchOperation) entryOf() (string, string, error) {
	parts := op.segments()
	if len(parts) != 2 {
		return "", "", op.invalid()
	}

	return parts[0], parts[1], nil
}

// invalid refuses an operation the target does not have.
func (op PatchOperation) invalid() error {
	return badRequest("Invalid patch path " + op.Path + " for operation " + op.Op)
}

// text sets *dst to the value, or empties it on remove.
func (op PatchOperation) text(dst *string) error {
	switch op.Op {
	case opAdd, opReplace:
		*dst = op.Value
	case opRemove:
		*dst = ""
	default:
		return op.invalid()
	}

	return nil
}

// boolean replaces *dst with the value.
func (op PatchOperation) boolean(dst *bool) error {
	value, err := strconv.ParseBool(op.Value)
	if err != nil || op.Op != opReplace {
		return op.invalid()
	}

	*dst = value

	return nil
}

// number replaces *dst with the value.
func (op PatchOperation) number(dst *int32) error {
	value, err := strconv.ParseInt(op.Value, 10, 32)
	if err != nil || op.Op != opReplace {
		return op.invalid()
	}

	*dst = int32(value)

	return nil
}

// patchEntry sets the entry called key of m to what parse makes of the value of
// op, or removes it, and returns the map.
func patchEntry[V any](
	op PatchOperation, m map[string]V, key string, parse func(string) (V, error),
) (map[string]V, error) {
	if op.Op == opRemove {
		delete(m, key)

		return m, nil
	}

	value, err := parse(op.Value)
	if err != nil || op.Op != opAdd && op.Op != opReplace {
		return m, op.invalid()
	}

	if m == nil {
		m = make(map[string]V)
	}

	m[key] = value

	return m, nil
}

// asText takes a value of a patch operation as it is.
func asText(value string) (string, error) {
	return value, nil
}

// member adds the value to *dst or removes it.
func (op PatchOperation) member(dst *[]string) error {
	switch op.Op {
	case opAdd:
		if !slices.Contains(*dst, op.Value) {
			*dst = append(*dst, op.Value)
		}
	case opRemove:
		*dst = slices.DeleteFunc(*dst, func(v string) bool { return v == op.Value })
	default:
		return op.invalid()
	}

	return nil
}

// applyPatch applies ops to entity, a copy of what is stored, so that the caller
// keeps the stored one if an operation cannot be applied.
func applyPatch[T any](entity *T, ops []PatchOperation, apply func(*T, PatchOperation) error) error {
	for _, op := range ops {
		if err := apply(entity, op); err != nil {
			return err
		}
	}

	return nil
}
