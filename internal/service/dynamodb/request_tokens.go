package dynamodb

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sync"
	"time"
)

const (
	// tokenLifetime is how long after a transaction its ClientRequestToken
	// stands for it.
	tokenLifetime = 10 * time.Minute
	// maxClientRequestToken is the longest ClientRequestToken.
	maxClientRequestToken = 36
)

// The refusals of a ClientRequestToken that is already in use.
const (
	errCodeIdempotentParameterMismatch = "IdempotentParameterMismatchException"
	errCodeTransactionInProgress       = "TransactionInProgressException"
)

// requestTokens remembers the ClientRequestTokens of the transactions that are
// running or succeeded within tokenLifetime. They do not survive a restart. The
// zero value is ready to use.
type requestTokens struct {
	mu   sync.Mutex
	used map[string]tokenUse
}

// tokenUse is what a token stands for. completed is zero while the transaction
// runs.
type tokenUse struct {
	request   [sha256.Size]byte
	completed time.Time
}

// begin claims the token for a request. replayed reports that the same request
// already succeeded under it, so that it must not be applied again. A caller
// that gets neither replayed nor an error must call end.
func (t *requestTokens) begin(token string, request []byte, now time.Time) (replayed bool, err error) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for other, use := range t.used {
		if !use.completed.IsZero() && now.Sub(use.completed) >= tokenLifetime {
			delete(t.used, other)
		}
	}

	sum := sha256.Sum256(request)

	use, taken := t.used[token]

	switch {
	case !taken:
		if t.used == nil {
			t.used = map[string]tokenUse{}
		}

		t.used[token] = tokenUse{request: sum}

		return false, nil
	case use.request != sum:
		return false, &TableError{
			Code:    errCodeIdempotentParameterMismatch,
			Message: "Specified idempotent token was used with different request parameters within the idempotency window",
		}
	case use.completed.IsZero():
		return false, &TableError{
			Code:    errCodeTransactionInProgress,
			Message: "The transaction with the given request token is already in progress.",
		}
	default:
		return true, nil
	}
}

// end records that the transaction of the token succeeded, or frees the token
// of one that did not.
func (t *requestTokens) end(token string, succeeded bool, now time.Time) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !succeeded {
		delete(t.used, token)

		return
	}

	use := t.used[token]
	use.completed = now
	t.used[token] = use
}

// transactWrite runs a TransactWriteItems, once for each ClientRequestToken.
func (s *Service) transactWrite(ctx context.Context, req *TransactWriteItemsRequest) ([]CancellationReason, error) {
	token := req.ClientRequestToken
	if token == "" {
		return s.runTransaction(ctx, req)
	}

	if len(token) > maxClientRequestToken {
		return nil, newValidationException(fmt.Sprintf(validationErrorPrefix+
			"Value '%s' at 'clientRequestToken' failed to satisfy constraint: "+
			"Member must have length less than or equal to %d", token, maxClientRequestToken))
	}

	parameters := *req
	parameters.ClientRequestToken = ""

	request, err := json.Marshal(parameters)
	if err != nil {
		return nil, fmt.Errorf("transact-write-items failed: %w", err)
	}

	replayed, err := s.tokens.begin(token, request, time.Now())
	if err != nil || replayed {
		return nil, err
	}

	succeeded := false

	defer func() { s.tokens.end(token, succeeded, time.Now()) }()

	reasons, err := s.runTransaction(ctx, req)
	succeeded = err == nil

	return reasons, err
}

// runTransaction applies the actions of the request.
func (s *Service) runTransaction(ctx context.Context, req *TransactWriteItemsRequest) ([]CancellationReason, error) {
	reasons, err := s.storage.TransactWriteItems(ctx, req.TransactItems)
	if err != nil {
		return reasons, fmt.Errorf("transact-write-items failed: %w", err)
	}

	return reasons, nil
}
