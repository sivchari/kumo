package cognito

import "slices"

// usernameAttributeName returns the attribute that a username in this form is
// the value of: email, phone_number, or "" for neither.
func usernameAttributeName(username string) string {
	switch {
	case emailUsernamePattern.MatchString(username):
		return attrNameEmail
	case phoneUsernamePattern.MatchString(username):
		return attrNamePhoneNumber
	default:
		return ""
	}
}

// userLocked returns the user of the pool whom a request means by username, or
// nil when there is none. The caller must hold s.mu.
//
// In a pool that signs users in by attributes, that is the user who now has
// username as one of them, or has it as sub, or else is stored under it. The
// last keeps the Username that is reported usable after the attribute it came
// from has changed.
func (s *MemoryStorage) userLocked(userPoolID, username string) *User {
	users := s.Users[userPoolID]

	pool := s.UserPools[userPoolID]
	if pool == nil || len(pool.UsernameAttributes) == 0 {
		return users[username]
	}

	if username == "" {
		return nil
	}

	stored := users[username]
	if stored != nil && stored.signsInWith(pool, username) {
		return stored
	}

	var bySub *User

	for _, user := range users {
		if user.signsInWith(pool, username) {
			return user
		}

		if user.Sub == username {
			bySub = user
		}
	}

	if bySub != nil {
		return bySub
	}

	return stored
}

// signInUserLocked is userLocked for signing in, where an email address or phone
// number that a user is stored under no longer counts once their attribute has
// another value or has been deleted. The caller must hold s.mu.
func (s *MemoryStorage) signInUserLocked(userPoolID, username string) *User {
	user := s.userLocked(userPoolID, username)

	pool := s.UserPools[userPoolID]
	if user == nil || pool == nil || user.Username != username || user.Sub == username || user.signsInWith(pool, username) {
		return user
	}

	own := usernameAttributeName(username)
	replaced := user.UsernameReplaced || userAttributeValue(user.Attributes, own) != ""

	if replaced && slices.Contains(pool.UsernameAttributes, own) {
		return nil
	}

	return user
}

// signsInWith reports whether value is that of an attribute of u by which pool
// signs users in.
func (u *User) signsInWith(pool *UserPool, value string) bool {
	return slices.ContainsFunc(u.Attributes, func(a UserAttribute) bool {
		return a.Value == value && slices.Contains(pool.UsernameAttributes, a.Name)
	})
}

// usernameTakenLocked reports whether another user of the pool is already
// stored under the username of a new user, or signs in with it or with one of
// the attributes the new user would sign in with. The caller must hold s.mu.
func (s *MemoryStorage) usernameTakenLocked(user *User) bool {
	if _, ok := s.Users[user.UserPoolID][user.Username]; ok || s.signInUserLocked(user.UserPoolID, user.Username) != nil {
		return true
	}

	pool := s.UserPools[user.UserPoolID]

	return pool != nil && slices.ContainsFunc(user.Attributes, func(a UserAttribute) bool {
		return slices.Contains(pool.UsernameAttributes, a.Name) && s.signInUserLocked(user.UserPoolID, a.Value) != nil
	})
}
