package sesv2

import (
	"context"
	"net/http"
	"slices"
	"time"
)

// The quota of an account with production access, which kumo reports but does
// not enforce.
const (
	max24HourSend = 50000
	maxSendRate   = 14
)

// quotaPeriod is the time that SentLast24Hours counts.
const quotaPeriod = 24 * time.Hour

// GetAccount returns the sending quota and the suppression settings.
func (s *MemoryStorage) GetAccount(_ context.Context) (*GetAccountResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sent := 0
	since := time.Now().Add(-quotaPeriod)

	for _, email := range s.SentEmails {
		if email.SentAt.After(since) {
			sent += RecipientCount(email)
		}
	}

	account := &GetAccountResponse{
		EnforcementStatus:       "HEALTHY",
		ProductionAccessEnabled: true,
		SendingEnabled:          true,
		SendQuota:               SendQuota{Max24HourSend: max24HourSend, MaxSendRate: maxSendRate, SentLast24Hours: float64(sent)},
		// A new account suppresses for both reasons.
		SuppressionAttributes: SuppressionSettings{SuppressedReasons: []string{reasonBounce, reasonComplaint}},
	}

	if settings := s.Suppression; settings != nil {
		account.SuppressionAttributes = *settings
		account.SuppressionAttributes.SuppressedReasons = append([]string{}, settings.SuppressedReasons...)
	}

	return account, nil
}

// PutSuppressionSettings replaces the suppression settings of the account.
func (s *MemoryStorage) PutSuppressionSettings(_ context.Context, settings *SuppressionSettings) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.Suppression = &SuppressionSettings{
		SuppressedReasons:    slices.Clone(settings.SuppressedReasons),
		ValidationAttributes: settings.ValidationAttributes,
	}

	s.saveLocked()

	return nil
}

// RecipientCount returns the number of recipients of a message, which is what
// SES counts against the quota.
func RecipientCount(email *SentEmail) int {
	d := email.Destination
	if d == nil {
		return 0
	}

	return len(d.ToAddresses) + len(d.CcAddresses) + len(d.BccAddresses)
}

// GetAccount handles the GetAccount operation.
func (s *Service) GetAccount(w http.ResponseWriter, r *http.Request) {
	account, err := s.storage.GetAccount(r.Context())
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, account)
}

// PutAccountSuppressionAttributes handles the PutAccountSuppressionAttributes
// operation.
func (s *Service) PutAccountSuppressionAttributes(w http.ResponseWriter, r *http.Request) {
	var req SuppressionSettings
	if !readRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.PutSuppressionSettings(r.Context(), &req))
}
