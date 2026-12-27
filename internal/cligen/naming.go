package cligen

import (
	"regexp"
	"strings"
	"unicode"
)

// The patterns of botocore's xform_name, which the AWS CLI names its commands
// and parameters with: a word starts at a capitalized word and at a capital
// that follows a lower-case letter or a digit, so digits stay with the word
// before them. A plural acronym at the end of a name, such as "ARNs", is one
// word. botocore also lists a few operation names by hand, none of which kumo
// serves.
var (
	capitalizedWordPattern = regexp.MustCompile(`(.)([A-Z][a-z]+)`)
	wordEndPattern         = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	pluralAcronymPattern   = regexp.MustCompile(`[A-Z]{2,}s$`)
)

// initialisms are the acronyms legacyKebabCase keeps together. Sorted
// longest-first so matching is greedy and unambiguous.
var initialisms = []string{
	"JSON", "HTML", "HTTP", "CIDR",
	"URL", "ARN", "AWS", "KMS", "SSE", "ACL", "MFA", "API", "TTL", "VPC",
	"ID",
}

// toKebabCase converts a Go exported identifier (struct field name, method
// name) into the name the AWS CLI gives the flag or command, e.g. "QueueURL"
// -> "queue-url", "Ipv6CidrBlock" -> "ipv6-cidr-block".
func toKebabCase(name string) string {
	if loc := pluralAcronymPattern.FindStringIndex(name); loc != nil {
		name = name[:loc[0]] + "-" + strings.ToLower(name[loc[0]:])
	}

	name = capitalizedWordPattern.ReplaceAllString(name, "${1}-${2}")
	name = wordEndPattern.ReplaceAllString(name, "${1}-${2}")

	// A name that is nothing but a plural acronym got a leading separator.
	return strings.ToLower(strings.TrimPrefix(name, "-"))
}

// toWords splits a Go exported identifier into human-readable, space
// separated words with only the first word capitalized, e.g. "QueueName" ->
// "Queue name". Used for generated flag/command descriptions.
func toWords(name string) string {
	words := strings.ReplaceAll(toKebabCase(name), "-", " ")
	if words == "" {
		return words
	}

	return strings.ToUpper(words[:1]) + words[1:]
}

// legacyKebabCase is the spelling earlier versions of the CLI derived, which
// is still accepted wherever it differs from toKebabCase: it splits digits
// from their word and unknown acronyms into letters, e.g. "ipv-6-cidr-block".
func legacyKebabCase(name string) string {
	return strings.ToLower(strings.Join(splitWords(name), "-"))
}

// splitWords splits a Go exported identifier into its constituent words,
// treating known initialisms (see initialisms) as single words and grouping
// consecutive digits together.
func splitWords(name string) []string {
	runes := []rune(name)
	n := len(runes)

	var words []string

	for i := 0; i < n; {
		switch {
		case unicode.IsDigit(runes[i]):
			j := i + 1
			for j < n && unicode.IsDigit(runes[j]) {
				j++
			}

			words = append(words, string(runes[i:j]))
			i = j
		case matchInitialism(runes, i) != "":
			w := matchInitialism(runes, i)
			words = append(words, w)
			i += len(w)
		case unicode.IsUpper(runes[i]):
			j := i + 1
			for j < n && unicode.IsLower(runes[j]) {
				j++
			}

			words = append(words, string(runes[i:j]))
			i = j
		case unicode.IsLower(runes[i]):
			j := i + 1
			for j < n && unicode.IsLower(runes[j]) {
				j++
			}

			words = append(words, string(runes[i:j]))
			i = j
		default:
			i++
		}
	}

	return words
}

// matchInitialism returns the longest initialism matching runes at pos, or ""
// if none matches. A match is only accepted when it is not immediately
// followed by a lowercase letter (which would mean the uppercase run is
// actually the start of a normal capitalized word, e.g. "Url" is not "URL"+"l").
func matchInitialism(runes []rune, pos int) string {
	remaining := string(runes[pos:])

	for _, init := range initialisms {
		if !strings.HasPrefix(remaining, init) {
			continue
		}

		end := pos + len(init)
		if end == len(runes) || !unicode.IsLower(runes[end]) {
			return init
		}
	}

	return ""
}
