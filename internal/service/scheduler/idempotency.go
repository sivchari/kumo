package scheduler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// Creation identifies the request that created a resource, so that a retry of
// that request is answered like the first attempt.
type Creation struct {
	ClientToken string `json:"clientToken,omitempty"`
	Digest      string `json:"digest,omitempty"`
}

func newCreation(token string, request any) (Creation, error) {
	data, err := json.Marshal(request)
	if err != nil {
		return Creation{}, fmt.Errorf("failed to identify the request: %w", err)
	}

	digest := sha256.Sum256(data)

	return Creation{ClientToken: token, Digest: hex.EncodeToString(digest[:])}, nil
}

// repeats reports whether c is a retry of first: the same request with the same
// client token.
func (c Creation) repeats(first Creation) bool {
	return c.ClientToken != "" && c == first
}
