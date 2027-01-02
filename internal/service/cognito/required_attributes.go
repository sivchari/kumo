package cognito

import (
	"slices"
	"strings"
)

// requires reports whether the pool was created with the attribute called name
// as a required one. Every user has a sub without anyone giving it.
func (p *UserPool) requires(name string) bool {
	return name != attrNameSub && p != nil && slices.ContainsFunc(p.Schema, func(a SchemaAttributeOutput) bool {
		return a.Required && a.Name == name
	})
}

// missingAttributes returns the names of the required attributes that
// attributes have no value for, in the order of the schema.
func (p *UserPool) missingAttributes(attributes []UserAttribute) []string {
	if p == nil {
		return nil
	}

	var missing []string

	for i := range p.Schema {
		name := p.Schema[i].Name
		if p.requires(name) && userAttributeValue(attributes, name) == "" {
			missing = append(missing, name)
		}
	}

	return missing
}

// checkRequired refuses attributes without one that the pool requires.
func (p *UserPool) checkRequired(attributes []UserAttribute) error {
	missing := p.missingAttributes(attributes)
	if len(missing) == 0 {
		return nil
	}

	return nonConforming(missing...)
}

// nonConforming returns the error for a request that leaves out the required
// attributes called names.
func nonConforming(names ...string) error {
	complaints := make([]string, len(names))
	for i, name := range names {
		complaints[i] = name + ": The attribute is required"
	}

	return invalidParameter("Attributes did not conform to the schema: " + strings.Join(complaints, "\n"))
}

// checkSchema refuses the schema of a new pool when it requires a custom
// attribute, which Cognito cannot.
func checkSchema(schema []SchemaAttributeOutput) error {
	for i := range schema {
		if schema[i].Required && !slices.Contains(standardAttributes, schema[i].Name) {
			return invalidParameter(msgRequiredCustomAttribute)
		}
	}

	return nil
}
