package sesv2

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
)

const (
	thisKeyword = "this"

	// maxRenderSize bounds what rendering one part may do, at the size that SES
	// limits a message to, and maxPartialDepth how far partials nest. Without
	// them a partial that calls itself never ends.
	maxRenderSize   = 40 << 20
	maxPartialDepth = 100
)

// renderTemplate renders the parts of content with data, without HTML escaping,
// matching SES.
//
// Supported Handlebars syntax: {{name}} and {{{name}}}, paths such as {{a.b}},
// {{this.name}}, {{items.0}} and {{items.[0]}}, {{#if}} and {{#each}} with
// {{else}}, inline partials, and \{{ for a literal "{{". A missing value fails
// the rendering, except as a condition or list, and null renders as an empty
// string.
func renderTemplate(content *EmailTemplateContent, data string) (*EmailTemplateContent, error) {
	if content == nil {
		return nil, fmt.Errorf("template content is required")
	}

	values, err := templateData(data)
	if err != nil {
		return nil, err
	}

	result := &EmailTemplateContent{}
	for _, part := range []struct {
		source string
		target *string
	}{
		{content.Subject, &result.Subject},
		{content.Text, &result.Text},
		{content.HTML, &result.HTML},
	} {
		rendered, err := renderTemplatePart(part.source, values)
		if err != nil {
			return nil, err
		}

		*part.target = rendered
	}

	return result, nil
}

// templateData reads the JSON object that a template is rendered with.
func templateData(data string) (map[string]any, error) {
	if data == "" {
		data = "{}"
	}

	decoder := json.NewDecoder(strings.NewReader(data))
	decoder.UseNumber()

	var values map[string]any
	if err := decoder.Decode(&values); err != nil || values == nil {
		return nil, fmt.Errorf("template data must be a JSON object")
	}

	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, fmt.Errorf("template data must contain a single JSON object")
	}

	return values, nil
}

// checkSubstitutionOnly refuses what a template written into a request cannot
// do, which is all but substituting values.
func checkSubstitutionOnly(content *EmailTemplateContent) error {
	for _, source := range []string{content.Subject, content.Text, content.HTML} {
		tokens, err := scanTemplate(source)
		if err != nil {
			return err
		}

		if slices.ContainsFunc(tokens, func(n templateNode) bool { return n.kind != nodeText && n.kind != nodeValue }) {
			return fmt.Errorf("a template in the request only substitutes values")
		}
	}

	return nil
}

func renderTemplatePart(source string, values map[string]any) (string, error) {
	part, err := parseTemplate(source)
	if err != nil {
		return "", err
	}

	r := &templateRenderer{partials: part.partials, remaining: maxRenderSize}
	if err := r.render(part.nodes, values); err != nil {
		return "", err
	}

	return r.out.String(), nil
}

// templateRenderer writes the nodes of one part.
type templateRenderer struct {
	out      strings.Builder
	partials map[string][]templateNode
	// remaining is what is left of maxRenderSize, and depth how many partials
	// are being written.
	remaining, depth int
}

// render writes nodes with current as the value that paths start from.
func (r *templateRenderer) render(nodes []templateNode, current any) error {
	for i := range nodes {
		if err := r.renderNode(&nodes[i], current); err != nil {
			return err
		}
	}

	return nil
}

func (r *templateRenderer) renderNode(node *templateNode, current any) error {
	// Every node counts, so that partials which write nothing end as well.
	r.remaining--

	switch node.kind {
	case nodeValue:
		value, err := templateValue(current, node.text)
		if err != nil {
			return err
		}

		return r.write(value)
	case nodeIf:
		if value, found := lookupTemplatePath(current, node.text); found && truthy(value) {
			return r.render(node.body, current)
		}

		return r.render(node.inverse, current)
	case nodeEach:
		return r.renderEach(node, current)
	case nodePartial:
		return r.renderPartial(node.text, current)
	case nodeText, nodeInline, nodeElse, nodeEnd:
		// Of these the parser leaves only text in the tree.
		return r.write(node.text)
	}

	return nil
}

func (r *templateRenderer) write(s string) error {
	r.remaining -= len(s)
	if r.remaining < 0 {
		return fmt.Errorf("the rendered template is too large")
	}

	r.out.WriteString(s)

	return nil
}

func (r *templateRenderer) renderEach(node *templateNode, current any) error {
	value, _ := lookupTemplatePath(current, node.text)

	items := templateItems(value)
	if len(items) == 0 {
		return r.render(node.inverse, current)
	}

	for _, item := range items {
		if err := r.render(node.body, item); err != nil {
			return err
		}
	}

	return nil
}

func (r *templateRenderer) renderPartial(name string, current any) error {
	body, defined := r.partials[name]
	if !defined {
		return fmt.Errorf("partial %q is not defined in the template", name)
	}

	if r.depth == maxPartialDepth || r.remaining < 0 {
		return fmt.Errorf("partial %q is nested too deeply or repeated too often", name)
	}

	r.depth++
	defer func() { r.depth-- }()

	return r.render(body, current)
}

// templateItems returns what each goes through: the elements of a list, or the
// values of an object in the order of their keys.
func templateItems(value any) []any {
	switch v := value.(type) {
	case []any:
		return v
	case map[string]any:
		items := make([]any, 0, len(v))
		for _, key := range slices.Sorted(maps.Keys(v)) {
			items = append(items, v[key])
		}

		return items
	default:
		return nil
	}
}

// truthy reports whether if takes value as true, as Handlebars does.
func truthy(value any) bool {
	switch v := value.(type) {
	case nil:
		return false
	case bool:
		return v
	case string:
		return v != ""
	case json.Number:
		f, err := v.Float64()

		return err != nil || f != 0
	case []any:
		return len(v) > 0
	default:
		return true
	}
}

// splitTemplatePath splits a Handlebars path into segments. Segments are
// separated by dots; a segment may be wrapped in brackets, e.g. items.[0].
func splitTemplatePath(path string) ([]string, error) {
	var segments []string

	for rest := path; ; {
		var segment string

		if strings.HasPrefix(rest, "[") {
			end := strings.Index(rest, "]")
			if end < 0 {
				return nil, fmt.Errorf("unsupported template expression %q", path)
			}

			segment, rest = rest[1:end], rest[end+1:]
		} else {
			end := strings.Index(rest, ".")
			if end < 0 {
				end = len(rest)
			}

			segment, rest = rest[:end], rest[end:]
		}

		if segment == "" || strings.ContainsAny(segment, "{}#/>!&@[]()~ \t\r\n") {
			return nil, fmt.Errorf("unsupported template expression %q", path)
		}

		segments = append(segments, segment)

		if rest == "" {
			return segments, nil
		}

		if !strings.HasPrefix(rest, ".") || len(rest) == 1 {
			return nil, fmt.Errorf("unsupported template expression %q", path)
		}

		rest = rest[1:]
	}
}

// lookupTemplatePath returns what path names, starting from current, which is
// also what "this" names.
func lookupTemplatePath(current any, path string) (any, bool) {
	segments, err := splitTemplatePath(path)
	if err != nil {
		return nil, false
	}

	if segments[0] == thisKeyword {
		segments = segments[1:]
	}

	value := current

	for _, key := range segments {
		var found bool

		value, found = lookupTemplateSegment(value, key)
		if !found {
			return nil, false
		}
	}

	return value, true
}

func templateValue(current any, path string) (string, error) {
	value, found := lookupTemplatePath(current, path)
	if !found {
		return "", fmt.Errorf("missing template attribute %q", path)
	}

	switch value := value.(type) {
	case nil:
		return "", nil
	case string:
		return value, nil
	case json.Number:
		return value.String(), nil
	case bool:
		return strconv.FormatBool(value), nil
	default:
		return "", fmt.Errorf("template attribute %q must be a scalar", path)
	}
}

// lookupTemplateSegment resolves one path segment against an object key or a
// numeric array index.
func lookupTemplateSegment(value any, key string) (any, bool) {
	switch container := value.(type) {
	case map[string]any:
		v, ok := container[key]

		return v, ok
	case []any:
		index, err := strconv.Atoi(key)
		if err != nil || index < 0 || index >= len(container) {
			return nil, false
		}

		return container[index], true
	default:
		return nil, false
	}
}

// resolveSendTemplate returns the stored template that template names, or the
// one it holds, which has no name. It must be called with s.mu held.
func (s *MemoryStorage) resolveSendTemplate(template *Template) (*EmailTemplate, error) {
	switch {
	case template.TemplateName != "":
		tmpl, exists := s.EmailTemplates[template.TemplateName]
		if !exists {
			return nil, &IdentityError{Code: errNotFound, Message: msgEmailTemplateNotExist}
		}

		return tmpl, nil
	case template.TemplateContent != nil:
		return &EmailTemplate{TemplateContent: template.TemplateContent}, nil
	case template.TemplateArn != "":
		return nil, &IdentityError{
			Code:    errBadRequest,
			Message: "TemplateArn resolution is not supported; TemplateName is required",
		}
	default:
		return nil, &IdentityError{Code: errBadRequest, Message: msgTemplateNameRequired}
	}
}

// populateTemplatedEmail renders tmpl with data and fills the rendered fields of
// sent. It is shared by SendEmail and SendBulkEmail so both record identical
// SentEmail shapes. The render error is returned unwrapped so callers can map it
// to a request-level or per-entry failure.
func populateTemplatedEmail(sent *SentEmail, tmpl *EmailTemplate, templateName, data string) error {
	if tmpl.Name == "" {
		if err := checkSubstitutionOnly(tmpl.TemplateContent); err != nil {
			return err
		}
	}

	rendered, err := renderTemplate(tmpl.TemplateContent, data)
	if err != nil {
		return err
	}

	sent.Subject, sent.Body, sent.HTMLBody = rendered.Subject, rendered.Text, rendered.HTML
	sent.TemplateName = templateName
	sent.TemplateData = data

	return nil
}
