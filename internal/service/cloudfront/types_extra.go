package cloudfront

import (
	"encoding/xml"
	"slices"
)

// rawElement is an element of a distribution configuration that kumo does not
// act on, kept so that it reads back as it was sent. The Terraform provider
// plans a change for every setting that does not.
type rawElement struct {
	XMLName xml.Name
	Inner   string `xml:",innerxml"`
}

// hasElement reports whether elements include one named name.
func hasElement(elements []rawElement, name string) bool {
	return slices.ContainsFunc(elements, func(e rawElement) bool { return e.XMLName.Local == name })
}
