package cognito

import "slices"

// verified is the value of a "_verified" attribute for an address or number
// that has been verified.
const verified = "true"

// codeAttribute returns the attribute of a user that Cognito sends their codes
// to, or "" when the pool sends none: one of those that it verifies by itself,
// the phone number before the email address.
func (p *UserPool) codeAttribute(attributes []UserAttribute) string {
	for _, name := range []string{attrNamePhoneNumber, attrNameEmail} {
		if slices.Contains(p.AutoVerifiedAttrs, name) && userAttributeValue(attributes, name) != "" {
			return name
		}
	}

	return ""
}

// verify marks the attribute called name as verified. It replaces the
// attributes of the user rather than writing to them, which others may read.
func (u *User) verify(name string) {
	u.Attributes = setAttribute(slices.Clone(u.Attributes), name+verifiedSuffix, verified)
}
