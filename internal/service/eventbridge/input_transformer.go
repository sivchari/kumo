package eventbridge

import (
	"bytes"
	"encoding/json"
	"maps"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/eventpattern"
)

// The variables of an input template that EventBridge fills itself.
const (
	variableRuleARN       = "aws.events.rule-arn"
	variableRuleName      = "aws.events.rule-name"
	variableIngestionTime = "aws.events.event.ingestion-time"
	variableEvent         = "aws.events.event"
	variableEventJSON     = "aws.events.event.json"
)

// matchedRule is what the reserved variables of an input template say about
// the delivery of an event.
type matchedRule struct {
	arn        string
	name       string
	ingestedAt time.Time
}

// missingValue is the value of a variable whose path selects nothing.
type missingValue struct{}

// applyInputTransformer returns the InputTemplate of transformer with its
// <name> variables replaced, or nil when payload is not a JSON object.
//
// The template is read once, so a value that holds "<name>" stays as it is. A
// name that is neither in InputPathsMap nor reserved is left as written.
func applyInputTransformer(payload []byte, transformer *InputTransformer, rule matchedRule) []byte {
	event := eventpattern.Decode(payload)
	if event == nil {
		return nil
	}

	values := make(map[string]any, len(transformer.InputPathsMap))

	for name, path := range transformer.InputPathsMap {
		value, ok := lookupJSONPath(event, path)
		if !ok {
			value = missingValue{}
		}

		values[name] = value
	}

	envelope := maps.Clone(event)
	delete(envelope, "detail")

	maps.Copy(values, map[string]any{
		variableRuleARN:       rule.arn,
		variableRuleName:      rule.name,
		variableIngestionTime: rule.ingestedAt.UTC().Format(time.RFC3339),
		variableEvent:         envelope,
		variableEventJSON:     json.RawMessage(payload),
	})

	return renderTemplate(transformer.InputTemplate, values)
}

// renderTemplate replaces the variables of template with their values.
func renderTemplate(template string, values map[string]any) []byte {
	var out bytes.Buffer

	inString, escaped := false, false

	for i := 0; i < len(template); i++ {
		c := template[i]

		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = inString
		case c == '"':
			inString = !inString
		case c == '<':
			if name, ok := variableAt(template[i:], values); ok {
				writeVariable(&out, values[name], inString)
				i += len(name) + 1

				continue
			}
		}

		out.WriteByte(c)
	}

	return out.Bytes()
}

// variableAt returns the name of the variable that text starts with.
func variableAt(text string, values map[string]any) (string, bool) {
	name, _, closed := strings.Cut(text[1:], ">")
	if !closed {
		return "", false
	}

	_, ok := values[name]

	return name, ok
}

// writeVariable writes value where its variable stood: as a JSON value outside
// the strings of the template, and as it reads inside one.
//
// Inside a string nothing is escaped, and the quotes of an object or array are
// removed, as EventBridge does. A missing value leaves an empty string.
func writeVariable(out *bytes.Buffer, value any, inString bool) {
	switch v := value.(type) {
	case missingValue:
		if !inString {
			out.WriteString(`""`)
		}
	case string:
		if inString {
			out.WriteString(v)

			return
		}

		out.Write(encodeJSON(v))
	default:
		encoded := encodeJSON(v)
		if inString {
			encoded = bytes.ReplaceAll(encoded, []byte(`"`), nil)
		}

		out.Write(encoded)
	}
}

// encodeJSON encodes a decoded JSON value, leaving <, > and & as they are.
func encodeJSON(value any) []byte {
	var out bytes.Buffer

	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		return []byte("null")
	}

	return bytes.TrimSuffix(out.Bytes(), []byte("\n"))
}
