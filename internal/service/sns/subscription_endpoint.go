package sns

import (
	"fmt"
	"net/url"
	"strings"
	"unicode"
)

// endpointRules tells for each protocol a subscription can have which
// endpoints it can deliver to.
// See https://docs.aws.amazon.com/sns/latest/api/API_Subscribe.html
var endpointRules = map[string]func(endpoint string) bool{
	protocolHTTP:        isURLWithScheme(protocolHTTP),
	protocolHTTPS:       isURLWithScheme(protocolHTTPS),
	protocolEmail:       isEmailAddress,
	protocolEmailJSON:   isEmailAddress,
	protocolSMS:         isSMSNumber,
	protocolSQS:         isResourceARN(protocolSQS, ""),
	protocolApplication: isEndpointARN,
	protocolLambda:      isResourceARN(protocolLambda, "function:"),
	protocolFirehose:    isResourceARN(protocolFirehose, "deliverystream/"),
}

// arnEndpointForms names, for the protocols whose endpoint is the ARN of
// another service, the form an endpoint that is no ARN at all lacks.
var arnEndpointForms = map[string]string{
	protocolSQS:      "SQS endpoint ARN",
	protocolLambda:   "Lambda endpoint ARN",
	protocolFirehose: "Firehose endpoint ARN",
}

// checkEndpoint refuses a protocol SNS does not have, and an endpoint the
// protocol cannot deliver to.
func checkEndpoint(protocol, endpoint string) error {
	fits, known := endpointRules[protocol]
	if !known {
		return &TopicError{Code: errInvalidParameter, Message: fmt.Sprintf("Invalid parameter: Protocol %s is not supported", protocol)}
	}

	if fits(endpoint) {
		return nil
	}

	member := "Endpoint"
	if form, ok := arnEndpointForms[protocol]; ok && !strings.HasPrefix(endpoint, "arn:") {
		member = form
	}

	return &TopicError{Code: errInvalidParameter, Message: "Invalid parameter: " + member}
}

func isURLWithScheme(scheme string) func(string) bool {
	return func(endpoint string) bool {
		parsed, err := url.Parse(endpoint)

		return err == nil && parsed.Scheme == scheme && parsed.Host != ""
	}
}

func isEmailAddress(endpoint string) bool {
	local, domain, found := strings.Cut(endpoint, "@")

	return found && local != "" && domain != "" && !strings.Contains(domain, "@") &&
		!strings.ContainsFunc(endpoint, unicode.IsSpace)
}

// isSMSNumber takes an E.164 number with or without its plus sign.
func isSMSNumber(endpoint string) bool {
	return e164Pattern.MatchString("+" + strings.TrimPrefix(endpoint, "+"))
}

// isResourceARN reports whether an endpoint is the ARN of a resource of
// service whose name follows prefix.
func isResourceARN(service, prefix string) func(string) bool {
	return func(endpoint string) bool {
		resource, ok := arnResourceOf(endpoint, service)
		if !ok {
			return false
		}

		name, found := strings.CutPrefix(resource, prefix)

		return found && name != ""
	}
}
