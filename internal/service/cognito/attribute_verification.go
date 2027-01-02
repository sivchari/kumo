package cognito

import (
	"context"
	"maps"
	"net/http"
	"slices"
	"time"
)

// attributeCodeLifetime is how long the code that verifies an email address or
// phone number stays good.
const attributeCodeLifetime = 24 * time.Hour

// GetUserAttributeVerificationCode handles the GetUserAttributeVerificationCode
// API, with which users ask for the code that verifies their email address or
// phone number.
func (s *Service) GetUserAttributeVerificationCode(w http.ResponseWriter, r *http.Request) {
	var req GetUserAttributeVerificationCodeRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	details, err := s.storage.SendAttributeCode(r.Context(), req.AccessToken, req.AttributeName)
	writeCodeDelivery(w, details, err)
}

// VerifyUserAttribute handles the VerifyUserAttribute API.
func (s *Service) VerifyUserAttribute(w http.ResponseWriter, r *http.Request) {
	var req VerifyUserAttributeRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.VerifyAttribute(r.Context(), req.AccessToken, req.AttributeName, req.Code))
}

// SendAttributeCode sends the user of accessToken the code that verifies their
// attribute called name, which is email or phone_number.
func (s *MemoryStorage) SendAttributeCode(_ context.Context, accessToken, name string) (*CodeDeliveryDetails, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.tokenUserLocked(accessToken)
	if err != nil {
		return nil, err
	}

	if err := checkVerifiable(name); err != nil {
		return nil, err
	}

	value := userAttributeValue(user.Attributes, name)
	if value == "" {
		return nil, invalidParameter("User does not have an attribute " + name + " to verify")
	}

	user = s.editUserLocked(user)
	user.VerificationExpires = withExpiry(user.VerificationExpires, name, time.Now().Add(attributeCodeLifetime))

	s.saveLocked()

	return deliveryDetails(name, value), nil
}

// VerifyAttribute marks the attribute called name of the user of accessToken as
// verified, who shows with code that it reaches them.
func (s *MemoryStorage) VerifyAttribute(_ context.Context, accessToken, name, code string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.tokenUserLocked(accessToken)
	if err != nil {
		return err
	}

	if err := checkVerifiable(name); err != nil {
		return err
	}

	// Nobody was sent a code for a value that has changed since.
	if time.Now().After(user.VerificationExpires[name]) {
		return &ServiceError{Code: errExpiredCode, Message: "Invalid code provided, please request a code again."}
	}

	if code != confirmationCode {
		return &ServiceError{Code: errCodeMismatch, Message: msgCodeMismatch}
	}

	// Cognito moves an alias to whoever verifies it last.
	pool := s.UserPools[user.UserPoolID]
	proven := setAttribute(slices.Clone(user.Attributes), name+verifiedSuffix, verified)

	if err := s.claimAliasesLocked(pool, user, user.Attributes, proven, true); err != nil {
		return err
	}

	user = s.editUserLocked(user)
	user.VerificationExpires = maps.Clone(user.VerificationExpires)
	delete(user.VerificationExpires, name)
	user.Attributes = proven
	user.UserLastModified = time.Now()

	s.saveLocked()

	return nil
}

// checkVerifiable refuses the name of an attribute that no code verifies.
func checkVerifiable(name string) error {
	if name != attrNameEmail && name != attrNamePhoneNumber {
		return invalidParameter("Only email and phone_number can be verified")
	}

	return nil
}

// withExpiry returns a copy of codes in which that of the attribute called name
// is good until expires.
func withExpiry(codes map[string]time.Time, name string, expires time.Time) map[string]time.Time {
	copied := make(map[string]time.Time, len(codes)+1)
	maps.Copy(copied, codes)
	copied[name] = expires

	return copied
}

// codesAfterChange returns the codes that a user has after their attributes
// went from before to after: those of values that changed are no longer good,
// and a new value that the pool verifies by itself is sent one.
func (p *UserPool) codesAfterChange(codes map[string]time.Time, before, after []UserAttribute) map[string]time.Time {
	for _, name := range []string{attrNameEmail, attrNamePhoneNumber} {
		value := userAttributeValue(after, name)
		if value == userAttributeValue(before, name) {
			continue
		}

		codes = maps.Clone(codes)
		delete(codes, name)

		if p != nil && value != "" && slices.Contains(p.AutoVerifiedAttrs, name) &&
			userAttributeValue(after, name+verifiedSuffix) != verified {
			codes = withExpiry(codes, name, time.Now().Add(attributeCodeLifetime))
		}
	}

	return codes
}

// sentCodes says where the codes went that a change of attributes, from before
// to after, sent.
func sentCodes(before, after *User) []CodeDeliveryDetails {
	var sent []CodeDeliveryDetails

	for _, name := range []string{attrNameEmail, attrNamePhoneNumber} {
		value := userAttributeValue(after.Attributes, name)
		if value != userAttributeValue(before.Attributes, name) && !after.VerificationExpires[name].IsZero() {
			sent = append(sent, *deliveryDetails(name, value))
		}
	}

	return sent
}
