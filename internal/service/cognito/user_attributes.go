package cognito

import (
	"context"
	"net/http"
	"slices"
	"time"
)

const (
	errAliasExists = "AliasExistsException"
	// unverified is the value of a "_verified" attribute for an address or
	// number that has not been verified.
	unverified = "false"
)

// AdminUpdateUserAttributes handles the AdminUpdateUserAttributes API.
func (s *Service) AdminUpdateUserAttributes(w http.ResponseWriter, r *http.Request) {
	var req AdminUpdateUserAttributesRequest
	if !decodeCognitoRequest(w, r, &req) || !requireAttributes(w, "UserAttributes", len(req.UserAttributes)) {
		return
	}

	err := s.storage.ChangeUserAttributes(r.Context(), req.UserPoolID, req.Username, req.UserAttributes)
	writeEmpty(w, err)
}

// AdminDeleteUserAttributes handles the AdminDeleteUserAttributes API.
func (s *Service) AdminDeleteUserAttributes(w http.ResponseWriter, r *http.Request) {
	var req AdminDeleteUserAttributesRequest
	if !decodeCognitoRequest(w, r, &req) || !requireAttributes(w, "UserAttributeNames", len(req.UserAttributeNames)) {
		return
	}

	changes := blankAttributes(req.UserAttributeNames)
	writeEmpty(w, s.storage.ChangeUserAttributes(r.Context(), req.UserPoolID, req.Username, changes))
}

// UpdateUserAttributes handles the UpdateUserAttributes API, with which users
// change their own attributes. Unlike an administrator, they cannot say that an
// address or number has been verified.
func (s *Service) UpdateUserAttributes(w http.ResponseWriter, r *http.Request) {
	var req UpdateUserAttributesRequest
	if !decodeCognitoRequest(w, r, &req) || !requireAttributes(w, "UserAttributes", len(req.UserAttributes)) {
		return
	}

	changes := slices.DeleteFunc(req.UserAttributes, func(a UserAttributeInput) bool {
		return a.Name == attrNameEmail+verifiedSuffix || a.Name == attrNamePhoneNumber+verifiedSuffix
	})

	before, err := s.storage.TokenUser(r.Context(), req.AccessToken)
	if err != nil {
		handleError(w, err)

		return
	}

	if err := s.storage.ChangeOwnAttributes(r.Context(), req.AccessToken, changes); err != nil {
		handleError(w, err)

		return
	}

	after, err := s.storage.TokenUser(r.Context(), req.AccessToken)
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, &UpdateUserAttributesResponse{CodeDeliveryDetailsList: sentCodes(before, after)})
}

// DeleteUserAttributes handles the DeleteUserAttributes API.
func (s *Service) DeleteUserAttributes(w http.ResponseWriter, r *http.Request) {
	var req DeleteUserAttributesRequest
	if !decodeCognitoRequest(w, r, &req) || !requireAttributes(w, "UserAttributeNames", len(req.UserAttributeNames)) {
		return
	}

	changes := blankAttributes(req.UserAttributeNames)
	writeEmpty(w, s.storage.ChangeOwnAttributes(r.Context(), req.AccessToken, changes))
}

// requireAttributes reports whether count attributes were given in the request
// field, and otherwise writes the error that the field is required.
func requireAttributes(w http.ResponseWriter, field string, count int) bool {
	if count == 0 {
		writeError(w, errInvalidParameter, field+" is required", http.StatusBadRequest)
	}

	return count > 0
}

// writeEmpty writes the response to a request that has nothing to answer with,
// or err when it could not be done.
func writeEmpty(w http.ResponseWriter, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	writeResponse(w, struct{}{})
}

// blankAttributes returns the changes that delete the attributes called names.
func blankAttributes(names []string) []UserAttributeInput {
	changes := make([]UserAttributeInput, 0, len(names))
	for _, name := range names {
		changes = append(changes, UserAttributeInput{Name: name})
	}

	return changes
}

// ChangeUserAttributes sets the attributes of a user to the values in changes,
// deleting those given a blank value.
func (s *MemoryStorage) ChangeUserAttributes(_ context.Context, userPoolID, username string, changes []UserAttributeInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.Users[userPoolID]; !ok {
		return &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	return s.changeAttributesLocked(user, changes)
}

// ChangeOwnAttributes is ChangeUserAttributes for the user whom accessToken
// stands for.
func (s *MemoryStorage) ChangeOwnAttributes(_ context.Context, accessToken string, changes []UserAttributeInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, err := s.tokenUserLocked(accessToken)
	if err != nil {
		return err
	}

	return s.changeAttributesLocked(user, changes)
}

// changeAttributesLocked applies changes to a user, who is replaced rather than
// written to because readers may still hold the old one. The caller must hold
// s.mu.
func (s *MemoryStorage) changeAttributesLocked(user *User, changes []UserAttributeInput) error {
	for _, change := range changes {
		if err := s.checkAttributeChangeLocked(user, change); err != nil {
			return err
		}
	}

	updated := *user
	updated.Attributes = changedAttributes(user.Attributes, changes)
	updated.UserLastModified = time.Now()

	pool := s.UserPools[user.UserPoolID]
	if err := s.claimAliasesLocked(pool, user, user.Attributes, updated.Attributes, false); err != nil {
		return err
	}

	updated.VerificationExpires = pool.codesAfterChange(user.VerificationExpires, user.Attributes, updated.Attributes)

	own := usernameAttributeName(user.Username)
	if value := userAttributeValue(updated.Attributes, own); value != userAttributeValue(user.Attributes, own) {
		updated.UsernameReplaced = value != user.Username
	}

	s.Users[user.UserPoolID][user.Username] = &updated

	s.saveLocked()

	return nil
}

// checkAttributeChangeLocked refuses a change to sub, which is immutable, and
// an email address or phone number that another user of the pool signs in with.
// The caller must hold s.mu.
func (s *MemoryStorage) checkAttributeChangeLocked(user *User, change UserAttributeInput) error {
	switch change.Name {
	case "":
		return &ServiceError{Code: errInvalidParameter, Message: "Attribute names cannot be empty"}
	case attrNameSub:
		return &ServiceError{Code: errInvalidParameter, Message: "Cannot change the immutable attribute sub"}
	}

	pool := s.UserPools[user.UserPoolID]
	if change.Value == "" && pool.requires(change.Name) && userAttributeValue(user.Attributes, change.Name) != "" {
		return nonConforming(change.Name)
	}

	if pool == nil || !slices.Contains(pool.UsernameAttributes, change.Name) ||
		userAttributeValue(user.Attributes, change.Name) == change.Value {
		return nil
	}

	if s.takenLocked(user.UserPoolID, change.Value, user) {
		return &ServiceError{Code: errAliasExists, Message: "An account with the given " + change.Name + " already exists."}
	}

	return nil
}

// changedAttributes returns current with changes applied, where a blank value
// deletes the attribute. A new email address or phone number is not verified
// unless changes say it is, and deleting one deletes what said it was.
func changedAttributes(current []UserAttribute, changes []UserAttributeInput) []UserAttribute {
	result := slices.Clone(current)
	for _, change := range changes {
		result = setAttribute(result, change.Name, change.Value)
	}

	for _, name := range []string{attrNameEmail, attrNamePhoneNumber} {
		before, after := userAttributeValue(current, name), userAttributeValue(result, name)
		verified := name + verifiedSuffix
		said := slices.ContainsFunc(changes, func(c UserAttributeInput) bool { return c.Name == verified })

		switch {
		case before == after:
		case after == "":
			result = setAttribute(result, verified, "")
		case !said && userAttributeValue(result, verified) != "":
			result = setAttribute(result, verified, unverified)
		}
	}

	return result
}

// setAttribute returns attributes with the one called name set to value, or
// without it when value is blank. It may change attributes.
func setAttribute(attributes []UserAttribute, name, value string) []UserAttribute {
	named := func(a UserAttribute) bool { return a.Name == name }

	if value == "" {
		return slices.DeleteFunc(attributes, named)
	}

	if i := slices.IndexFunc(attributes, named); i >= 0 {
		attributes[i].Value = value

		return attributes
	}

	return append(attributes, UserAttribute{Name: name, Value: value})
}

// userAttributeValue returns the value of the attribute called name, or "" when
// there is none.
func userAttributeValue(attributes []UserAttribute, name string) string {
	for _, attribute := range attributes {
		if attribute.Name == name {
			return attribute.Value
		}
	}

	return ""
}
