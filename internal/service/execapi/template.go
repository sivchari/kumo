package execapi

import (
	"net/http"
	"regexp"
	"strings"
)

// templateReference matches the references of a mapping template that kumo
// evaluates. Its groups are, in order: the function and path of $input.json or
// $input.path, the name of $input.params, $input.body, the name of a context
// variable and that of a stage variable.
var templateReference = regexp.MustCompile(`\$\{?(?:input\.(json|path)\(['"]([^'"]*)['"]\)|` +
	`input\.params\(['"]([^'"]*)['"]\)|(input\.body)|context\.([A-Za-z0-9_.]+)|stageVariables\.([A-Za-z0-9_]+))\}?`)

// templateLanguage matches what makes a mapping template more than its text:
// any other reference, and the directives of the Velocity Template Language.
var templateLanguage = regexp.MustCompile(`\$!?\{?[A-Za-z]|#(?:set|if|else|end|foreach|parse|include|stop|macro)\b|#[#*{]`)

// renderTemplate evaluates a mapping template against body and the request. It
// reports false for a template that needs more of the Velocity Template
// Language than the references kumo has.
func renderTemplate(template string, body []byte, r *http.Request, req *Request) (string, bool) {
	if templateLanguage.MatchString(templateReference.ReplaceAllString(template, "")) {
		return "", false
	}

	return templateReference.ReplaceAllStringFunc(template, func(reference string) string {
		groups := templateReference.FindStringSubmatch(reference)

		switch {
		case groups[1] != "":
			return inputValue(groups[1], groups[2], body)
		case strings.Contains(reference, "input.params"):
			return inputParameter(groups[3], r, req)
		case groups[4] != "":
			return string(body)
		case groups[5] != "":
			return contextVariable(groups[5], r, req)
		default:
			return req.StageVariables[groups[6]]
		}
	}), true
}

// inputValue returns $input.json(path), the JSON of what path selects in body,
// or $input.path(path), its text.
func inputValue(function, path string, body []byte) string {
	value, ok := selectJSON(body, path)

	switch {
	case !ok:
		return ""
	case function == "json":
		return encodeJSON(value)
	default:
		return jsonText(value)
	}
}

// inputParameter returns $input.params(name): the path parameter, query string
// parameter or header of that name, looked for in this order.
func inputParameter(name string, r *http.Request, req *Request) string {
	if value, ok := req.PathParameters[name]; ok {
		return value
	}

	if values := r.URL.Query()[name]; len(values) > 0 {
		return values[len(values)-1]
	}

	return r.Header.Get(name)
}
