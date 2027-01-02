package cognito

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// The parameters of the NEW_PASSWORD_REQUIRED challenge and of the answer to it.
const (
	paramNewPass            = "NEW_PASSWORD"
	paramRequiredAttributes = "requiredAttributes"
	paramUserAttributes     = "userAttributes"
)

// mustChangePassword reports whether the password of the user is a temporary
// one, which signs them in only to choose their own.
func (u *User) mustChangePassword() bool {
	return u.UserStatus == UserStatusForceChangePassword || u.UserStatus == UserStatusResetRequired
}

// challengeNewPasswordLocked asks a user who signed in with a temporary password
// for one of their own. The caller must hold s.mu.
func (s *MemoryStorage) challengeNewPasswordLocked(client *UserPoolClient, pool *UserPool, user *User) (*AuthContext, error) {
	attributes := map[string]string{}

	for _, attribute := range user.Attributes {
		if attribute.Name != attrNameSub {
			attributes[attribute.Name] = attribute.Value
		}
	}

	encoded, err := json.Marshal(attributes)
	if err != nil {
		return nil, fmt.Errorf("marshal user attributes: %w", err)
	}

	session := generateToken()
	s.holdChallengeLocked(session, &pendingChallenge{
		name: ChallengeNewPasswordRequired, clientID: client.ClientID, username: user.Username, sub: user.Sub,
		expires: time.Now().Add(challengeLifetime),
	})

	return &AuthContext{User: user, Pool: pool, Client: client, Challenge: &Challenge{
		Name:    ChallengeNewPasswordRequired,
		Session: session,
		Parameters: map[string]string{
			paramUserIDForSRP:       user.Username,
			paramRequiredAttributes: "[]",
			paramUserAttributes:     string(encoded),
		},
	}}, nil
}

// setNewPasswordLocked gives the user the password of the answer, with the
// attributes sent along, and signs them in. The caller must hold s.mu.
func (s *MemoryStorage) setNewPasswordLocked(clientID, session string, responses map[string]string) (*AuthContext, error) {
	pending, err := s.challengeLocked(session, ChallengeNewPasswordRequired, clientID)
	if err != nil {
		return nil, err
	}

	client, pool, user, err := s.signingInLocked(clientID, responses[paramUsername])
	if err != nil {
		return nil, err
	}

	if !pending.isFor(user) || !user.mustChangePassword() {
		return nil, invalidSession()
	}

	password := responses[paramNewPass]
	if password == "" {
		return nil, invalidParameter("Missing required parameter " + paramNewPass)
	}

	if err := pool.checkPassword(password); err != nil {
		return nil, err
	}

	var changes []UserAttributeInput

	for _, key := range slices.Sorted(maps.Keys(responses)) {
		// Only an administrator says that an address or number is verified.
		name, ok := strings.CutPrefix(key, paramUserAttributes+".")
		if ok && !strings.HasSuffix(name, verifiedSuffix) {
			changes = append(changes, UserAttributeInput{Name: name, Value: responses[key]})
		}
	}

	if err := s.changeAttributesLocked(user, changes); err != nil {
		return nil, err
	}

	delete(s.challenges, session)

	updated := s.editUserLocked(s.Users[user.UserPoolID][user.Username])
	updated.Password = password
	updated.UserStatus = UserStatusConfirmed

	return s.signInLocked(client, pool, updated)
}
