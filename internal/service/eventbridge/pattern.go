package eventbridge

import "github.com/sivchari/kumo/internal/eventpattern"

// decodeEnvelope decodes the envelope of an event for matching, so that it is
// parsed once however many rules it is matched against.
func decodeEnvelope(envelope []byte) map[string]any {
	return eventpattern.Decode(envelope)
}

// matchEventPattern reports whether the decoded envelope of an event matches an
// EventPattern.
func matchEventPattern(patternJSON string, event map[string]any) bool {
	if patternJSON == "" {
		// A rule without a pattern only runs on its schedule.
		return false
	}

	pattern := eventpattern.Decode([]byte(patternJSON))

	return pattern != nil && eventpattern.Compile(pattern).Matches(event)
}
