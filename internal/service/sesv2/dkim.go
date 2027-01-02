package sesv2

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// The origins of the DKIM key of an identity.
const (
	dkimOriginEasy     = "AWS_SES"
	dkimOriginExternal = "EXTERNAL"
)

// easyDkimTokenCount is the number of CNAME records of Easy DKIM.
const easyDkimTokenCount = 3

// VerificationToken returns the value of the TXT record that verifies the
// domain name. kumo has no DNS to look it up in, so it is derived from the name
// and stays the same.
func VerificationToken(name string) string {
	sum := sha256.Sum256([]byte("verification " + name))

	return base64.StdEncoding.EncodeToString(sum[:])
}

// easyDkimTokens returns the tokens of the Easy DKIM records of name, derived
// from it like the verification token.
func easyDkimTokens(name string) []string {
	tokens := make([]string, easyDkimTokenCount)

	for i := range tokens {
		sum := sha256.Sum256(fmt.Appendf(nil, "dkim %d %s", i, name))
		tokens[i] = hex.EncodeToString(sum[:sha256.Size/2])
	}

	return tokens
}

// dkimFor returns the DKIM attributes of the identity name that signs with the
// key of attrs, or with Easy DKIM if attrs gives no selector.
func dkimFor(name string, attrs *DkimSigningAttrs) *DkimAttributes {
	dkim := &DkimAttributes{
		SigningEnabled:          true,
		Status:                  statusSuccess,
		SigningAttributesOrigin: dkimOriginEasy,
		Tokens:                  easyDkimTokens(name),
	}

	if attrs != nil && attrs.DomainSigningSelector != "" {
		dkim.SigningAttributesOrigin = dkimOriginExternal
		dkim.Tokens = []string{attrs.DomainSigningSelector}
	}

	return dkim
}

// completeDkimTokens gives the identities saved with fewer Easy DKIM tokens
// than there are records the ones that are missing.
func completeDkimTokens(identities map[string]*EmailIdentity) {
	for name, identity := range identities {
		dkim := identity.DkimAttributes
		if dkim == nil || dkim.SigningAttributesOrigin != dkimOriginEasy || len(dkim.Tokens) >= easyDkimTokenCount {
			continue
		}

		dkim.Tokens = append(dkim.Tokens, easyDkimTokens(name)[len(dkim.Tokens):]...)
	}
}
