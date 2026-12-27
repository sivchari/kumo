package sns

import "strings"

// A NextToken is what the page it asks for starts at: the ARN of an item, or a
// phone number. The item may be gone, so only the shape of a token can tell
// whether it belongs to the list it is sent to.

// checkNextToken refuses a NextToken that cannot name an item of the list.
func checkNextToken(token string, ofList func(string) bool) error {
	if token == "" || ofList(token) {
		return nil
	}

	return invalidParameter("NextToken")
}

// isTopicToken reports whether token has the shape of a topic ARN. The region
// and account are not compared, as stored topics may be from other settings.
func isTopicToken(token string) bool {
	name, ok := snsResource(token)

	return ok && !strings.ContainsAny(name, ":/")
}

// isSubscriptionToken reports whether token has the shape of a subscription
// ARN.
func isSubscriptionToken(token string) bool {
	resource, ok := snsResource(token)

	return ok && strings.Count(resource, ":") == 1
}
