package sesv2

import "slices"

// The clone methods copy a record before it leaves the storage lock, so that no
// caller shares memory with a later write.

func (l *ContactList) clone() *ContactList {
	c := *l
	c.Topics = slices.Clone(l.Topics)
	c.Tags = slices.Clone(l.Tags)

	return &c
}

func (i *EmailIdentity) clone() *EmailIdentity {
	c := *i
	c.Tags = slices.Clone(i.Tags)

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
	c.VdmOptions = clonePointer(s.VdmOptions)
	c.ArchivingOptions = clonePointer(s.ArchivingOptions)
	c.Tags = slices.Clone(s.Tags)

	if c.SuppressionOptions = clonePointer(s.SuppressionOptions); c.SuppressionOptions != nil {
		c.SuppressionOptions.SuppressedReasons = slices.Clone(c.SuppressionOptions.SuppressedReasons)
	}

	c.EventDestinations = nil
	for _, destination := range s.EventDestinations {
		c.EventDestinations = append(c.EventDestinations, destination.clone())
	}

	return &c
}

func (d *EventDestination) clone() *EventDestination {
	c := *d
	c.MatchingEventTypes = slices.Clone(d.MatchingEventTypes)
	c.SnsDestination = clonePointer(d.SnsDestination)
	c.EventBridgeDestination = clonePointer(d.EventBridgeDestination)
	c.KinesisFirehoseDestination = clonePointer(d.KinesisFirehoseDestination)
	c.PinpointDestination = clonePointer(d.PinpointDestination)

	if c.CloudWatchDestination = clonePointer(d.CloudWatchDestination); c.CloudWatchDestination != nil {
		c.CloudWatchDestination.DimensionConfigurations = slices.Clone(c.CloudWatchDestination.DimensionConfigurations)
	}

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
