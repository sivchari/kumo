package dynamodb

import (
	"errors"
	"testing"
	"time"
)

// The integration tests cannot reach the 10 minutes a token is remembered, nor
// hold one transaction while another arrives.
func TestRequestTokensBegin_InProgressAndExpired(t *testing.T) {
	t.Parallel()

	var tokens requestTokens

	start := time.Now()
	claim := func(request string, now time.Time) (bool, string) {
		replayed, err := tokens.begin("token", []byte(request), now)

		var refused *TableError
		if errors.As(err, &refused) {
			return replayed, refused.Code
		}

		return replayed, ""
	}

	if replayed, code := claim("first", start); replayed || code != "" {
		t.Fatalf("first claim: replayed=%v code=%q", replayed, code)
	}

	if _, code := claim("first", start.Add(time.Hour)); code != errCodeTransactionInProgress {
		t.Fatalf("while running: code=%q", code)
	}

	tokens.end("token", true, start.Add(time.Hour))

	if replayed, _ := claim("first", start.Add(time.Hour+tokenLifetime-time.Second)); !replayed {
		t.Fatal("not replayed within the lifetime")
	}

	if replayed, code := claim("second", start.Add(time.Hour+tokenLifetime)); replayed || code != "" {
		t.Fatalf("after the lifetime: replayed=%v code=%q", replayed, code)
	}
}
