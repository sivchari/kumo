package kinesis

import (
	"context"
	"fmt"
	"net/http"
	"time"
)

// The states of a minimum throughput billing commitment.
const (
	commitmentEnabled  = "ENABLED"
	commitmentDisabled = "DISABLED"
	commitmentEnding   = "ENABLED_UNTIL_EARLIEST_ALLOWED_END"

	// minCommitment is the shortest a commitment lasts.
	minCommitment = 24 * time.Hour
)

// commitment is the latest minimum throughput billing commitment of the
// account. An account without one has never committed.
type commitment struct {
	StartedAt time.Time `json:"startedAt"`
	// EndsAt is when a commitment that was disabled stops, and zero for one
	// that was not.
	EndsAt time.Time `json:"endsAt"`
}

func (c *commitment) status(now time.Time) string {
	switch {
	case c == nil:
		return commitmentDisabled
	case c.EndsAt.IsZero():
		return commitmentEnabled
	case now.Before(c.EndsAt):
		return commitmentEnding
	default:
		return commitmentDisabled
	}
}

func (c *commitment) output(now time.Time) ThroughputCommitment {
	out := ThroughputCommitment{Status: c.status(now)}
	if c == nil {
		return out
	}

	out.StartedAt = newTimestamp(c.StartedAt)
	out.EarliestAllowedEndAt = newTimestamp(c.StartedAt.Add(minCommitment))

	if out.Status == commitmentDisabled {
		out.EndedAt = newTimestamp(c.EndsAt)
	}

	return out
}

// AccountSettings returns the settings of the account.
func (s *MemoryStorage) AccountSettings(_ context.Context) (*AccountSettingsResponse, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return &AccountSettingsResponse{MinimumThroughputBillingCommitment: s.Commitment.output(time.Now())}, nil
}

// UpdateAccountSettings starts or ends the throughput commitment. One that is
// disabled within its first day stops when that is over, unless it is enabled
// again before.
func (s *MemoryStorage) UpdateAccountSettings(_ context.Context, status string) (*AccountSettingsResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	active := s.Commitment.status(now) != commitmentDisabled

	switch {
	case status == commitmentEnabled && active:
		s.Commitment = &commitment{StartedAt: s.Commitment.StartedAt}
	case status == commitmentEnabled:
		s.Commitment = &commitment{StartedAt: now}
	case status != commitmentDisabled:
		return nil, &ServiceError{Code: errValidation, Message: "Status must be ENABLED or DISABLED"}
	case !active:
		// Terraform reads this message as there being nothing to disable.
		return nil, &ServiceError{Code: errValidation, Message: "Account isn't opted in to the minimum throughput billing commitment"}
	default:
		end := s.Commitment.StartedAt.Add(minCommitment)
		if now.After(end) {
			end = now
		}

		s.Commitment = &commitment{StartedAt: s.Commitment.StartedAt, EndsAt: end}
	}

	s.saveLocked()

	return &AccountSettingsResponse{MinimumThroughputBillingCommitment: s.Commitment.output(now)}, nil
}

// DescribeAccountSettings handles the DescribeAccountSettings API.
func (s *Service) DescribeAccountSettings(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.describeAccountSettings)
}

func (s *Service) describeAccountSettings(ctx context.Context, _ *EmptyRequest) (*AccountSettingsResponse, error) {
	settings, err := s.storage.AccountSettings(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to describe account settings: %w", err)
	}

	return settings, nil
}

// UpdateAccountSettings handles the UpdateAccountSettings API.
func (s *Service) UpdateAccountSettings(w http.ResponseWriter, r *http.Request) {
	serve(w, r, s.updateAccountSettings)
}

func (s *Service) updateAccountSettings(ctx context.Context, req *UpdateAccountSettingsRequest) (*AccountSettingsResponse, error) {
	var status string
	if req.MinimumThroughputBillingCommitment != nil {
		status = req.MinimumThroughputBillingCommitment.Status
	}

	settings, err := s.storage.UpdateAccountSettings(ctx, status)
	if err != nil {
		return nil, fmt.Errorf("failed to update account settings: %w", err)
	}

	return settings, nil
}
