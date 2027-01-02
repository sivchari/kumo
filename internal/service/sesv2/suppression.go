package sesv2

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"
)

// The reasons for which an address is on the suppression list.
const (
	reasonBounce    = "BOUNCE"
	reasonComplaint = "COMPLAINT"
)

const msgSuppressedNotExist = "The address is not on the suppression list"

// PutSuppressedDestination adds an address to the suppression list, or changes
// why it is on it. Messages to it are recorded all the same, as kumo delivers
// none.
func (s *MemoryStorage) PutSuppressedDestination(_ context.Context, address, reason string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if address == "" || (reason != reasonBounce && reason != reasonComplaint) {
		return &IdentityError{Code: errBadRequest, Message: "EmailAddress and a Reason of BOUNCE or COMPLAINT are required"}
	}

	s.SuppressedDestinations[address] = &SuppressedDestination{EmailAddress: address, Reason: reason, LastUpdateTime: time.Now()}

	s.saveLocked()

	return nil
}

// GetSuppressedDestination returns an address of the suppression list.
func (s *MemoryStorage) GetSuppressedDestination(_ context.Context, address string) (*SuppressedDestination, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	destination, exists := s.SuppressedDestinations[address]
	if !exists {
		return nil, &IdentityError{Code: errNotFound, Message: msgSuppressedNotExist}
	}

	found := *destination

	return &found, nil
}

// DeleteSuppressedDestination takes an address off the suppression list.
func (s *MemoryStorage) DeleteSuppressedDestination(_ context.Context, address string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.SuppressedDestinations[address]; !exists {
		return &IdentityError{Code: errNotFound, Message: msgSuppressedNotExist}
	}

	delete(s.SuppressedDestinations, address)

	s.saveLocked()

	return nil
}

// ListSuppressedDestinations returns the addresses of the suppression list.
func (s *MemoryStorage) ListSuppressedDestinations(_ context.Context) ([]*SuppressedDestination, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	destinations := make([]*SuppressedDestination, 0, len(s.SuppressedDestinations))

	for _, address := range slices.Sorted(maps.Keys(s.SuppressedDestinations)) {
		destination := *s.SuppressedDestinations[address]
		destinations = append(destinations, &destination)
	}

	return destinations, nil
}

// PutSuppressedDestination handles the PutSuppressedDestination operation.
func (s *Service) PutSuppressedDestination(w http.ResponseWriter, r *http.Request) {
	var req PutSuppressedDestinationRequest
	if !readRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.PutSuppressedDestination(r.Context(), req.EmailAddress, req.Reason))
}

// GetSuppressedDestination handles the GetSuppressedDestination operation.
func (s *Service) GetSuppressedDestination(w http.ResponseWriter, r *http.Request) {
	destination, err := s.storage.GetSuppressedDestination(r.Context(), r.PathValue("emailAddress"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetSuppressedDestinationResponse{SuppressedDestination: suppressedResponse(destination)})
}

// DeleteSuppressedDestination handles the DeleteSuppressedDestination
// operation.
func (s *Service) DeleteSuppressedDestination(w http.ResponseWriter, r *http.Request) {
	writeEmpty(w, s.storage.DeleteSuppressedDestination(r.Context(), r.PathValue("emailAddress")))
}

// ListSuppressedDestinations handles the ListSuppressedDestinations operation.
func (s *Service) ListSuppressedDestinations(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	matches, err := suppressionFilter(query["Reason"], query.Get("StartDate"), query.Get("EndDate"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	destinations, err := s.storage.ListSuppressedDestinations(r.Context())
	if err != nil {
		writeStorageError(w, err)

		return
	}

	destinations = slices.DeleteFunc(destinations, func(d *SuppressedDestination) bool { return !matches(d) })

	page, next, err := Paginate(destinations, func(d *SuppressedDestination) string { return d.EmailAddress },
		query.Get("NextToken"), int(parsePageSize(query.Get("PageSize"))))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	response := ListSuppressedDestinationsResponse{SuppressedDestinationSummaries: []suppressedDestinationResponse{}, NextToken: next}
	for _, destination := range page {
		response.SuppressedDestinationSummaries = append(response.SuppressedDestinationSummaries, suppressedResponse(destination))
	}

	writeJSONResponse(w, response)
}

// suppressionFilter returns what tells whether an address is listed for one of
// reasons, any if there are none, and changed between start and end.
func suppressionFilter(reasons []string, start, end string) (func(*SuppressedDestination) bool, error) {
	from, to := time.Time{}, time.Time{}

	for _, date := range []struct {
		text   string
		target *time.Time
	}{{start, &from}, {end, &to}} {
		if date.text == "" {
			continue
		}

		parsed, err := time.Parse(time.RFC3339Nano, date.text)
		if err != nil {
			return nil, &IdentityError{Code: errBadRequest, Message: "Invalid date: " + date.text}
		}

		*date.target = parsed
	}

	return func(d *SuppressedDestination) bool {
		return (len(reasons) == 0 || slices.Contains(reasons, d.Reason)) &&
			!d.LastUpdateTime.Before(from) && (to.IsZero() || !d.LastUpdateTime.After(to))
	}, nil
}

func suppressedResponse(d *SuppressedDestination) suppressedDestinationResponse {
	return suppressedDestinationResponse{EmailAddress: d.EmailAddress, Reason: d.Reason, LastUpdateTime: epochSeconds(d.LastUpdateTime)}
}
