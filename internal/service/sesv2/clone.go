package sesv2

import "slices"

// The clone methods copy a record before it leaves the storage lock, so that no
// caller shares memory with a later write.

func (i *EmailIdentity) clone() *EmailIdentity {
	c := *i

	if i.DkimAttributes != nil {
		dkim := *i.DkimAttributes
		dkim.Tokens = slices.Clone(dkim.Tokens)
		c.DkimAttributes = &dkim
	}

	return &c
}

func (s *ConfigurationSet) clone() *ConfigurationSet {
	c := *s
	c.DeliveryOptions = clonePointer(s.DeliveryOptions)
	c.ReputationOptions = clonePointer(s.ReputationOptions)
	c.SendingOptions = clonePointer(s.SendingOptions)
	c.TrackingOptions = clonePointer(s.TrackingOptions)
	c.Tags = slices.Clone(s.Tags)

	return &c
}

func (t *EmailTemplate) clone() *EmailTemplate {
	c := *t
	c.TemplateContent = clonePointer(t.TemplateContent)

	return &c
}

func clonePointer[T any](p *T) *T {
	if p == nil {
		return nil
	}

	c := *p

	return &c
}
