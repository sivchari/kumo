package cligen

import (
	"fmt"
	"go/token"
	"strings"
)

// reservedLocalNames are identifiers already used inside a generated leaf
// command's RunE closure (see templates/service.go.tmpl), plus predeclared
// Go identifiers that a field name could collide with (e.g. sfn's
// SendTaskFailure.Error field would otherwise lower-case to "error",
// shadowing the builtin error type that RunE's own signature needs). A flag
// variable name colliding with one of these is renamed by appending "Value".
var reservedLocalNames = map[string]bool{
	"cmd": true, "err": true, "cfg": true, "client": true,
	"input": true, "out": true, "ctx": true, "decoded": true,
	"parsed": true, "val": true, "raw": true,
	"error": true,
	// A field named Time would shadow the package that parses time flags.
	"time": true,
}

// buildFlagView computes the Go source snippets (variable declaration, flag
// registration, and input-field assignment) for one derived flag, and
// records any imports its FlagKind requires on imports.
func buildFlagView(f *FieldFlag, actionUse string, imports *importSet) (flagView, error) {
	v := flagVarName(f.FieldName)
	desc := toWords(f.FieldName)

	switch f.Kind {
	case FlagString:
		return stringFlag(f, v, desc), nil
	case FlagInt32:
		return intFlag(f, v, desc, "Int32Var", "aws.Int32"), nil
	case FlagInt64:
		return intFlag(f, v, desc, "Int64Var", "aws.Int64"), nil
	case FlagBool:
		return boolFlag(f, v, desc), nil
	case FlagStringEnum:
		imports.needTypes()

		return stringEnumFlag(f, v, desc), nil
	case FlagBytesBase64:
		return bytesBase64Flag(f, v, desc, actionUse), nil
	case FlagTime:
		imports.needTime()

		return timeFlag(f, v, desc, actionUse), nil
	case FlagStringArray:
		return stringArrayFlag(f, v, desc), nil
	case FlagStringEnumArray:
		imports.needTypes()

		return stringEnumArrayFlag(f, v, desc), nil
	case FlagStringMap, FlagJSONBlob:
		imports.needJSONParser(f.Blobs)

		return jsonBlobFlag(f, v, desc, actionUse), nil
	case FlagKV:
		imports.needKV()
		imports.needTypes()

		return kvFlag(f, v, desc, actionUse), nil
	case FlagKVArray:
		imports.needKV()
		imports.needTypes()

		return kvArrayFlag(f, v, desc, actionUse), nil
	case FlagCustomFunc:
		return customFuncFlag(f, v, desc, actionUse), nil
	default:
		return flagView{}, fmt.Errorf("unsupported flag kind %v for field %s", f.Kind, f.FieldName)
	}
}

// flagVarName derives a local RunE variable name from a struct field name,
// avoiding collisions with reservedLocalNames and Go keywords (e.g. a field
// named "Type" would otherwise lower-case to the reserved word "type").
func flagVarName(fieldName string) string {
	if fieldName == "" {
		return "value"
	}

	v := strings.ToLower(fieldName[:1]) + fieldName[1:]
	if reservedLocalNames[v] || token.IsKeyword(v) {
		v += "Value"
	}

	return v
}

// whenSet guards the assignment of a scalar field so that it runs whenever the
// user set the flag, as in the AWS CLI. Testing the value instead would drop
// false, 0 and "", which do not mean "unset" to every server.
//
// This reaches the server only for fields the SDK has as pointers: its
// serializers leave a zero value of any other field out of the request.
func whenSet(flagName, body string) string {
	return fmt.Sprintf("if cmd.Flags().Changed(%q) {\n\t%s\n}", flagName, body)
}

func stringFlag(f *FieldFlag, v, desc string) flagView {
	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc),
		Assign:   whenSet(f.FlagName, fmt.Sprintf("input.%s = %s", f.FieldName, pointerWrap(f, "aws.String", v))),
	}
}

func intFlag(f *FieldFlag, v, desc, registerFn, wrapFn string) flagView {
	goType := "int32"
	if registerFn == "Int64Var" {
		goType = "int64"
	}

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s %s", v, goType),
		Register: fmt.Sprintf("cmd.Flags().%s(&%s, %q, 0, %q)", registerFn, v, f.FlagName, desc),
		Assign:   whenSet(f.FlagName, fmt.Sprintf("input.%s = %s", f.FieldName, pointerWrap(f, wrapFn, v))),
	}
}

// boolFlag builds the two flags of a bool field. The second one sends the
// negation of the value given to it and cannot be combined with the first. It
// is named --no-x, as the AWS CLI names it, unless f.Negation says otherwise.
func boolFlag(f *FieldFlag, v, desc string) flagView {
	words, name := "No"+f.FieldName, "no-"+f.FlagName
	if f.Negation != "" {
		words, name = f.Negation, toKebabCase(f.Negation)
	}

	negation := flagVarName(words)

	return flagView{
		VarName: v,
		VarDecl: fmt.Sprintf("var %s bool\nvar %s bool", v, negation),
		Register: fmt.Sprintf("cmd.Flags().BoolVar(&%s, %q, false, %q)\ncmd.Flags().BoolVar(&%s, %q, false, %q)\ncmd.MarkFlagsMutuallyExclusive(%q, %q)",
			v, f.FlagName, desc, negation, name, toWords(words), f.FlagName, name),
		Assign: whenSet(f.FlagName, fmt.Sprintf("input.%s = %s", f.FieldName, pointerWrap(f, "aws.Bool", v))) + "\n\n" +
			whenSet(name, fmt.Sprintf("input.%s = %s", f.FieldName, pointerWrap(f, "aws.Bool", "!"+negation))),
	}
}

func stringEnumFlag(f *FieldFlag, v, desc string) flagView {
	typeName := "types." + f.ElemType.Name()

	body := fmt.Sprintf("input.%s = %s(%s)", f.FieldName, typeName, v)
	if f.Pointer {
		body = fmt.Sprintf("val := %s(%s)\n\tinput.%s = &val", typeName, v, f.FieldName)
	}

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc),
		Assign:   whenSet(f.FlagName, body),
	}
}

func bytesBase64Flag(f *FieldFlag, v, desc, actionUse string) flagView {
	assign := whenSet(f.FlagName, fmt.Sprintf(
		"decoded, err := decodeBlob(%s)\n\tif err != nil {\n\t\treturn fmt.Errorf(\"%s: decode --%s: %%w\", err)\n\t}\n\tinput.%s = decoded",
		v, actionUse, f.FlagName, f.FieldName,
	))

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc+" (binary, see --cli-binary-format)"),
		Assign:   assign,
	}
}

func timeFlag(f *FieldFlag, v, desc, actionUse string) flagView {
	set := fmt.Sprintf("input.%s = parsed", f.FieldName)
	if f.Pointer {
		set = fmt.Sprintf("input.%s = &parsed", f.FieldName)
	}

	assign := whenSet(f.FlagName, fmt.Sprintf(
		"parsed, err := time.Parse(time.RFC3339, %s)\n\tif err != nil {\n\t\treturn fmt.Errorf(\"%s: parse --%s: %%w\", err)\n\t}\n\t%s",
		v, actionUse, f.FlagName, set,
	))

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc+" (RFC3339)"),
		Assign:   assign,
	}
}

func stringArrayFlag(f *FieldFlag, v, desc string) flagView {
	assign := fmt.Sprintf("if len(%s) > 0 {\n\tinput.%s = %s\n}", v, f.FieldName, v)

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s []string", v),
		Register: fmt.Sprintf("cmd.Flags().StringArrayVar(&%s, %q, nil, %q)", v, f.FlagName, desc),
		Assign:   assign,
	}
}

func stringEnumArrayFlag(f *FieldFlag, v, desc string) flagView {
	typeName := "types." + f.ElemType.Name()

	assign := fmt.Sprintf(
		"for _, s := range %s {\n\tinput.%s = append(input.%s, %s(s))\n}",
		v, f.FieldName, f.FieldName, typeName,
	)

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s []string", v),
		Register: fmt.Sprintf("cmd.Flags().StringArrayVar(&%s, %q, nil, %q)", v, f.FlagName, desc),
		Assign:   assign,
	}
}

func jsonBlobFlag(f *FieldFlag, v, desc, actionUse string) flagView {
	parse := fmt.Sprintf("json.Unmarshal([]byte(%s), &input.%s)", v, f.FieldName)
	if f.Blobs {
		parse = fmt.Sprintf("cligen.UnmarshalJSONWithBlobs([]byte(%s), &input.%s, decodeBlob)", v, f.FieldName)
	}

	assign := fmt.Sprintf(
		"if %s != \"\" {\n\tif err := %s; err != nil {\n\t\treturn fmt.Errorf(\"%s: parse --%s: %%w\", err)\n\t}\n}",
		v, parse, actionUse, f.FlagName,
	)

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc+" (JSON)"),
		Assign:   assign,
	}
}

func kvFlag(f *FieldFlag, v, desc, actionUse string) flagView {
	typeName := "types." + f.ElemType.Name()

	set := fmt.Sprintf("input.%s = val", f.FieldName)
	if f.Pointer {
		set = fmt.Sprintf("input.%s = &val", f.FieldName)
	}

	assign := fmt.Sprintf(
		"if %s != \"\" {\n\tvar val %s\n\tif err := %s; err != nil {\n\t\treturn fmt.Errorf(\"%s: parse --%s: %%w\", err)\n\t}\n\t%s\n}",
		v, typeName, kvParseCall(f, v), actionUse, f.FlagName, set,
	)

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc+" (key=value,key2=value2)"),
		Assign:   assign,
	}
}

func kvArrayFlag(f *FieldFlag, v, desc, actionUse string) flagView {
	typeName := "types." + f.ElemType.Name()

	assign := fmt.Sprintf(
		"for _, raw := range %s {\n\tvar val %s\n\tif err := %s; err != nil {\n\t\treturn fmt.Errorf(\"%s: parse --%s: %%w\", err)\n\t}\n\tinput.%s = append(input.%s, val)\n}",
		v, typeName, kvParseCall(f, "raw"), actionUse, f.FlagName, f.FieldName, f.FieldName,
	)

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s []string", v),
		Register: fmt.Sprintf("cmd.Flags().StringArrayVar(&%s, %q, nil, %q)", v, f.FlagName, desc+" (key=value,key2=value2, repeatable)"),
		Assign:   assign,
	}
}

// kvParseCall is the generated call that parses the key=value pairs in the
// variable source into val.
func kvParseCall(f *FieldFlag, source string) string {
	if f.Blobs {
		return fmt.Sprintf("cligen.SetFieldsFromKVWithBlobs(reflect.ValueOf(&val).Elem(), %s, decodeBlob)", source)
	}

	return fmt.Sprintf("cligen.SetFieldsFromKV(reflect.ValueOf(&val).Elem(), %s)", source)
}

// customFuncFlag builds a flag for a FlagCustomFunc field: a raw string flag
// that, when non-empty, is decoded by calling f.CustomFunc (a hand-written
// cli package function, e.g. decodeDynamoDBJSON) instead of json.Unmarshal.
func customFuncFlag(f *FieldFlag, v, desc, actionUse string) flagView {
	set := fmt.Sprintf("input.%s = decoded", f.FieldName)
	if f.Pointer {
		set = fmt.Sprintf("input.%s = &decoded", f.FieldName)
	}

	assign := fmt.Sprintf(
		"if %s != \"\" {\n\tdecoded, err := %s(%s)\n\tif err != nil {\n\t\treturn fmt.Errorf(\"%s: parse --%s: %%w\", err)\n\t}\n\t%s\n}",
		v, f.CustomFunc, v, actionUse, f.FlagName, set,
	)

	return flagView{
		VarName:  v,
		VarDecl:  fmt.Sprintf("var %s string", v),
		Register: fmt.Sprintf("cmd.Flags().StringVar(&%s, %q, \"\", %q)", v, f.FlagName, desc+" (JSON)"),
		Assign:   assign,
	}
}

// pointerWrap returns wrapFn(v) when f.Pointer is true; used by scalar flag
// builders whose Input field is *T rather than T.
func pointerWrap(f *FieldFlag, wrapFn, v string) string {
	if !f.Pointer {
		return v
	}

	return fmt.Sprintf("%s(%s)", wrapFn, v)
}
