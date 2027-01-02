package execapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// JWT is a decoded JSON Web Token whose signature has not been checked.
type JWT struct {
	// Claims holds numbers as json.Number, which keeps their text.
	Claims map[string]any

	alg, keyID string
	signed     string // the header and payload the signature is over
	signature  []byte
}

// ParseJWT decodes a token of three base64url segments, and reports false when
// the payload is not a JSON object. A header or signature that cannot be decoded
// is left empty, and no key then verifies the token.
func ParseJWT(raw string) (*JWT, bool) {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 {
		return nil, false
	}

	token := &JWT{signed: parts[0] + "." + parts[1]}
	if !decodeSegment(parts[1], &token.Claims) || token.Claims == nil {
		return nil, false
	}

	var header struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}

	if decodeSegment(parts[0], &header) {
		token.alg, token.keyID = header.Alg, header.Kid
	}

	token.signature, _ = base64.RawURLEncoding.DecodeString(parts[2])

	return token, true
}

// decodeSegment unmarshals a base64url-encoded JSON segment into v.
func decodeSegment(segment string, v any) bool {
	data, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		return false
	}

	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()

	return decoder.Decode(v) == nil
}

// Current reports whether now is within the lifetime of the token: before exp,
// which is required, and not before nbf or iat where the token has them.
func (t *JWT) Current(now time.Time) bool {
	expires, ok := t.time("exp")
	if !ok || !now.Before(expires) {
		return false
	}

	for _, claim := range []string{"nbf", "iat"} {
		if _, present := t.Claims[claim]; !present {
			continue
		}

		if from, ok := t.time(claim); !ok || now.Before(from) {
			return false
		}
	}

	return true
}

// time returns a claim that holds seconds since the epoch.
func (t *JWT) time(claim string) (time.Time, bool) {
	number, ok := t.Claims[claim].(json.Number)
	if !ok {
		return time.Time{}, false
	}

	seconds, err := number.Float64()
	if err != nil {
		return time.Time{}, false
	}

	return time.Unix(int64(seconds), 0), true
}

// Claim returns a claim whose value is a string, and "" for any other.
func (t *JWT) Claim(name string) string {
	value, _ := t.Claims[name].(string)

	return value
}

// Scopes returns the scopes of the scope claim, a space-delimited string, and of
// the scp claim, which may be a list too.
func (t *JWT) Scopes() []string {
	scopes := strings.Fields(t.Claim("scope"))

	switch scp := t.Claims["scp"].(type) {
	case string:
		scopes = append(scopes, strings.Fields(scp)...)
	case []any:
		for _, item := range scp {
			if scope, ok := item.(string); ok {
				scopes = append(scopes, scope)
			}
		}
	}

	return scopes
}

// StringClaims renders every claim as a string, which is how API Gateway hands
// them to an integration.
func (t *JWT) StringClaims() map[string]string {
	claims := make(map[string]string, len(t.Claims))
	for name, value := range t.Claims {
		claims[name] = claimText(value)
	}

	return claims
}

// claimText returns the string form of a decoded claim value, "" for null.
func claimText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case json.Number:
		return value.String()
	case bool:
		return strconv.FormatBool(value)
	case nil:
		return ""
	default:
		data, err := json.Marshal(value)
		if err != nil {
			return ""
		}

		return string(data)
	}
}
