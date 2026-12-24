package ec2

// tagDescriptionFilters are the DescribeTags filters. A description is one tag
// of one resource, so the tag filters match that tag only.
var tagDescriptionFilters = filterTable[TagDescription]{
	held: map[string]func(TagDescription) []string{
		"key":           func(d TagDescription) []string { return []string{d.Key} },
		"resource-id":   func(d TagDescription) []string { return []string{d.ResourceID} },
		"resource-type": func(d TagDescription) []string { return []string{d.ResourceType} },
		"value":         func(d TagDescription) []string { return []string{d.Value} },
	},
	tags: func(d TagDescription) []Tag { return []Tag{{Key: d.Key, Value: d.Value}} },
}

// tagDescriptionKey orders tag descriptions by resource and then by tag key.
func tagDescriptionKey(d TagDescription) string {
	return d.ResourceID + "\x00" + d.Key
}
