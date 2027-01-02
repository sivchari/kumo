package cognito

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// verified is the value of a "_verified" attribute for an address or number
	// that has been verified.
	verified = "true"

	// resetCodeLifetime is how long the code of a password reset stays good.
	resetCodeLifetime = time.Hour

	errExpiredCode = "ExpiredCodeException"

	deliveryByEmail = "EMAIL"
	deliveryBySMS   = "SMS"

	// shownDigits is how many digits at the end of a phone number Cognito
	// shows.
	shownDigits = 4
)

// ForgotPassword handles the ForgotPassword API, which sends a user the code
// with which they choose a new password.
func (s *Service) ForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req ForgotPasswordRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if _, err := s.checkClient(r.Context(), req.ClientID, req.SecretHash, req.Username); err != nil {
		handleError(w, err)

		return
	}

	details, err := s.storage.ForgotPassword(r.Context(), req.ClientID, req.Username)
	writeCodeDelivery(w, details, err)
}

// AdminResetUserPassword handles the AdminResetUserPassword API, with which an
// administrator makes a user choose a new password.
func (s *Service) AdminResetUserPassword(w http.ResponseWriter, r *http.Request) {
	var req AdminResetUserPasswordRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	send := req.MessageAction != messageActionSuppress
	writeEmpty(w, s.storage.AdminResetUserPassword(r.Context(), req.UserPoolID, req.Username, send))
}

// AdminResetUserPassword takes away the password of a user, who cannot sign in
// before they have chosen one with ConfirmForgotPassword. Unless send is false
// they are sent the code for it, and otherwise get one with ForgotPassword.
func (s *MemoryStorage) AdminResetUserPassword(_ context.Context, userPoolID, username string, send bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	if err := user.checkResettable(); err != nil {
		return err
	}

	user = s.editUserLocked(user)
	user.UserStatus = UserStatusResetRequired
	user.ResetDemanded = true
	user.Password = ""
	user.UserLastModified = time.Now()
	user.ResetExpires = time.Time{}

	if send {
		user.ResetExpires = user.UserLastModified.Add(resetCodeLifetime)
	}

	s.saveLocked()

	return nil
}

// checkResettable refuses a reset of the password of a user who could not
// choose a new one.
func (u *User) checkResettable() error {
	if err := u.checkEnabled(); err != nil {
		return err
	}

	// Their temporary password is replaced by signing in with it.
	if u.UserStatus == UserStatusForceChangePassword {
		return &ServiceError{Code: errNotAuthorized, Message: "User password cannot be reset in the current state."}
	}

	if verifiedContact(u.Attributes) == "" {
		return invalidParameter("Cannot reset password for the user as there is no registered/verified email or phone_number")
	}

	return nil
}

// checkPasswordSet refuses the sign-in of a user whose password an
// administrator has reset.
func (u *User) checkPasswordSet() error {
	if u.UserStatus == UserStatusResetRequired {
		return &ServiceError{Code: errPasswordResetRequired, Message: "Password reset required for the user"}
	}

	return nil
}

// ConfirmForgotPassword handles the ConfirmForgotPassword API.
func (s *Service) ConfirmForgotPassword(w http.ResponseWriter, r *http.Request) {
	var req ConfirmForgotPasswordRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if _, err := s.checkClient(r.Context(), req.ClientID, req.SecretHash, req.Username); err != nil {
		handleError(w, err)

		return
	}

	writeEmpty(w, s.storage.ConfirmForgotPassword(r.Context(), req.ClientID, req.Username, req.ConfirmationCode, req.Password))
}

// ResendConfirmationCode handles the ResendConfirmationCode API, which sends
// the code of a sign-up again.
func (s *Service) ResendConfirmationCode(w http.ResponseWriter, r *http.Request) {
	var req ResendConfirmationCodeRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if _, err := s.checkClient(r.Context(), req.ClientID, req.SecretHash, req.Username); err != nil {
		handleError(w, err)

		return
	}

	details, err := s.storage.ResendConfirmationCode(r.Context(), req.ClientID, req.Username)
	writeCodeDelivery(w, details, err)
}

// ResendConfirmationCode says where the code of a sign-up that has yet to be
// confirmed goes, which only a pool that verifies an address or number by itself
// sends.
func (s *MemoryStorage) ResendConfirmationCode(_ context.Context, clientID, username string) (*CodeDeliveryDetails, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, pool, user, err := s.signingInLocked(clientID, username)
	if err != nil {
		return nil, err
	}

	if user.UserStatus != UserStatusUnconfirmed {
		return nil, invalidParameter("User is already confirmed.")
	}

	name := pool.codeAttribute(user.Attributes)
	if name == "" {
		return nil, invalidParameter("Cannot resend codes. Auto verification not turned on.")
	}

	return deliveryDetails(name, userAttributeValue(user.Attributes, name)), nil
}

// writeCodeDelivery writes where a code has gone, or err.
func writeCodeDelivery(w http.ResponseWriter, details *CodeDeliveryDetails, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &CodeDeliveryResponse{CodeDeliveryDetails: details})
}

// ForgotPassword starts a reset of the password of a user, who needs an email
// address or phone number that has been verified, to which the code goes.
func (s *MemoryStorage) ForgotPassword(_ context.Context, clientID, username string) (*CodeDeliveryDetails, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, _, user, err := s.signingInLocked(clientID, username)
	if err != nil {
		return nil, err
	}

	if err := user.checkResettable(); err != nil {
		return nil, err
	}

	name := verifiedContact(user.Attributes)
	user = s.editUserLocked(user)
	user.ResetExpires = time.Now().Add(resetCodeLifetime)

	s.saveLocked()

	return deliveryDetails(name, userAttributeValue(user.Attributes, name)), nil
}

// ConfirmForgotPassword gives a user who asked for a reset the password that
// they chose.
func (s *MemoryStorage) ConfirmForgotPassword(_ context.Context, clientID, username, code, password string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, pool, user, err := s.signingInLocked(clientID, username)
	if err != nil {
		return err
	}

	if err := user.checkEnabled(); err != nil {
		return err
	}

	// A user who asked for no reset has no code, and neither has one who has
	// used theirs.
	if time.Now().After(user.ResetExpires) {
		return &ServiceError{Code: errExpiredCode, Message: "Invalid code provided, please request a code again."}
	}

	if code != confirmationCode {
		return &ServiceError{Code: errCodeMismatch, Message: msgCodeMismatch}
	}

	if err := pool.checkPassword(password); err != nil {
		return err
	}

	user = s.editUserLocked(user)
	if user.UserStatus == UserStatusResetRequired {
		user.UserStatus = UserStatusConfirmed
	}

	user.Password = password
	user.ResetExpires = time.Time{}
	user.UserLastModified = time.Now()

	s.saveLocked()

	return nil
}

// verifiedContact returns the attribute that can receive the code of a password
// reset, the phone number before the email address, or "" when neither has been
// verified.
func verifiedContact(attributes []UserAttribute) string {
	for _, name := range []string{attrNamePhoneNumber, attrNameEmail} {
		if userAttributeValue(attributes, name) != "" && userAttributeValue(attributes, name+verifiedSuffix) == verified {
			return name
		}
	}

	return ""
}

// deliveryDetails says where the code for the attribute called name went,
// showing only as much of the address or number as its owner knows it by.
func deliveryDetails(name, value string) *CodeDeliveryDetails {
	medium, destination := deliveryBySMS, maskedNumber(value)
	if name == attrNameEmail {
		medium, destination = deliveryByEmail, maskedAddress(value)
	}

	return &CodeDeliveryDetails{AttributeName: name, DeliveryMedium: medium, Destination: destination}
}

// maskedAddress keeps the first letter of each part of an email address.
func maskedAddress(address string) string {
	local, domain, _ := strings.Cut(address, "@")
	first := func(part string) string {
		_, size := utf8.DecodeRuneInString(part)

		return part[:size] + "***"
	}

	return first(local) + "@" + first(domain)
}

// maskedNumber keeps the "+" and the last digits of a phone number.
func maskedNumber(number string) string {
	digits := strings.TrimPrefix(number, "+")
	hidden := max(len(digits)-shownDigits, 0)

	return "+" + strings.Repeat("*", hidden) + digits[hidden:]
}

// codeAttribute returns the attribute of a user that Cognito sends their codes
// to, or "" when the pool sends none: one of those that it verifies by itself,
// the phone number before the email address.
func (p *UserPool) codeAttribute(attributes []UserAttribute) string {
	for _, name := range []string{attrNamePhoneNumber, attrNameEmail} {
		if slices.Contains(p.AutoVerifiedAttrs, name) && userAttributeValue(attributes, name) != "" {
			return name
		}
	}

	return ""
}

// verify marks the attribute called name as verified. It replaces the
// attributes of the user rather than writing to them, which others may read.
func (u *User) verify(name string) {
	u.Attributes = setAttribute(slices.Clone(u.Attributes), name+verifiedSuffix, verified)
}
