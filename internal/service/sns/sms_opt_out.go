package sns

import (
	"context"
	"maps"
	"net/http"
	"regexp"
	"slices"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// SMS opt-out.
// See https://docs.aws.amazon.com/sns/latest/api/API_OptInPhoneNumber.html

// e164Pattern is the grammar of a phone number in E.164 format.
var e164Pattern = regexp.MustCompile(`^\+[1-9]\d{1,14}$`)

// validatePhoneNumber refuses a phone number that is not in E.164 format.
func validatePhoneNumber(phoneNumber string) *TopicError {
	if !e164Pattern.MatchString(phoneNumber) {
		return invalidParameter("PhoneNumber Reason: %s is not a phone number in E.164 format", phoneNumber)
	}

	return nil
}

// IsPhoneNumberOptedOut reports whether the phone holder has opted out of SMS
// messages from the account.
func (m *MemoryStorage) IsPhoneNumberOptedOut(_ context.Context, phoneNumber string) (bool, error) {
	if fault := validatePhoneNumber(phoneNumber); fault != nil {
		return false, fault
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	_, optedOut := m.OptedOutPhoneNumbers[phoneNumber]

	return optedOut, nil
}

// ListOptedOutPhoneNumbers returns one page of the opted-out phone numbers.
func (m *MemoryStorage) ListOptedOutPhoneNumbers(_ context.Context, nextToken string) ([]string, string, error) {
	if err := checkNextToken(nextToken, e164Pattern.MatchString); err != nil {
		return nil, "", err
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	page, next := pageOfSorted(slices.Sorted(maps.Keys(m.OptedOutPhoneNumbers)), nextToken)

	return slices.Clone(page), next, nil
}

// OptInPhoneNumber removes the phone number from the opted-out numbers. A
// number that is not opted out is left as it is.
func (m *MemoryStorage) OptInPhoneNumber(_ context.Context, phoneNumber string) error {
	if fault := validatePhoneNumber(phoneNumber); fault != nil {
		return fault
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, optedOut := m.OptedOutPhoneNumbers[phoneNumber]; !optedOut {
		return nil
	}

	delete(m.OptedOutPhoneNumbers, phoneNumber)

	m.saveLocked()

	return nil
}

// CheckIfPhoneNumberIsOptedOut handles the CheckIfPhoneNumberIsOptedOut action.
func (s *Service) CheckIfPhoneNumberIsOptedOut(w http.ResponseWriter, r *http.Request) {
	var req phoneNumberRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PhoneNumber == "" {
		writeTopicError(w, errInvalidParameter, "phoneNumber is required", http.StatusBadRequest)

		return
	}

	optedOut, err := s.storage.IsPhoneNumberOptedOut(r.Context(), req.PhoneNumber.String())
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLCheckIfPhoneNumberIsOptedOutResponse{
		Xmlns:                              snsXMLNS,
		CheckIfPhoneNumberIsOptedOutResult: XMLCheckIfPhoneNumberIsOptedOutResult{IsOptedOut: optedOut},
		ResponseMetadata:                   ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// ListPhoneNumbersOptedOut handles the ListPhoneNumbersOptedOut action.
func (s *Service) ListPhoneNumbersOptedOut(w http.ResponseWriter, r *http.Request) {
	var req listPhoneNumbersOptedOutRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	phoneNumbers, nextToken, err := s.storage.ListOptedOutPhoneNumbers(r.Context(), req.NextToken.String())
	if err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLListPhoneNumbersOptedOutResponse{
		Xmlns: snsXMLNS,
		ListPhoneNumbersOptedOutResult: XMLListPhoneNumbersOptedOutResult{
			PhoneNumbers: XMLPhoneNumbers{Member: phoneNumbers},
			NextToken:    nextToken,
		},
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}

// OptInPhoneNumber handles the OptInPhoneNumber action.
func (s *Service) OptInPhoneNumber(w http.ResponseWriter, r *http.Request) {
	var req phoneNumberRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeTopicError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.PhoneNumber == "" {
		writeTopicError(w, errInvalidParameter, "phoneNumber is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.OptInPhoneNumber(r.Context(), req.PhoneNumber.String()); err != nil {
		handleTopicError(w, err)

		return
	}

	writeXMLResponse(w, XMLOptInPhoneNumberResponse{
		Xmlns:            snsXMLNS,
		ResponseMetadata: ResponseMetadata{RequestID: uuid.New().String()},
	})
}
