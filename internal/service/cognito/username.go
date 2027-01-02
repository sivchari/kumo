package cognito

import (
	"cmp"
	"slices"
	"strings"
)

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
// The Username that is reported always means its user, whatever their
// attributes say by now. In a pool that signs users in by attributes, another
// value means the user who holds it.
func (s *MemoryStorage) userLocked(userPoolID, username string) *User {
	if user, ok := s.Users[userPoolID][s.UserPools[userPoolID].foldName(username)]; ok {
		return user
	}

	return s.holderLocked(userPoolID, username)
}

// foldName returns the form under which the pool compares and stores a name,
// which is in small letters when the pool does not tell them from capitals.
func (p *UserPool) foldName(name string) string {
	if p == nil || p.UsernameConfiguration == nil || p.UsernameConfiguration.CaseSensitive {
		return name
	}

	return strings.ToLower(name)
}

// signInUserLocked is userLocked for signing in: whoever holds the value comes
// first, and an email address or phone number that a user is stored under no
// longer counts once their attribute has another value or has been deleted. The
// caller must hold s.mu.
func (s *MemoryStorage) signInUserLocked(userPoolID, username string) *User {
	pool := s.UserPools[userPoolID]
	stored := s.Users[userPoolID][pool.foldName(username)]

	// No username has the form of an alias, so a name that none is stored under
	// can only be one.
	if stored == nil && pool != nil && len(pool.AliasAttributes) > 0 {
		return s.holderLocked(userPoolID, username)
	}

	if pool == nil || len(pool.UsernameAttributes) == 0 || (stored != nil && stored.signsInWith(pool, username)) {
		return stored
	}

	if holder := s.holderLocked(userPoolID, username); holder != nil || stored == nil {
		return holder
	}

	own := usernameAttributeName(username)
	replaced := stored.UsernameReplaced || userAttributeValue(stored.Attributes, own) != ""

	if replaced && slices.Contains(pool.UsernameAttributes, own) {
		return nil
	}

	return stored
}

// holderLocked returns the user of a pool that signs users in by attributes who
// has value as one of them, or else as sub, or nil. Of several holding it, as
// data saved by earlier versions can, the oldest is returned. In a pool with
// alias attributes it is the user who has value as an alias. The caller must
// hold s.mu.
func (s *MemoryStorage) holderLocked(userPoolID, value string) *User {
	pool := s.UserPools[userPoolID]
	if pool == nil || value == "" {
		return nil
	}

	if len(pool.UsernameAttributes) == 0 {
		return s.aliasHolderLocked(pool, value)
	}

	var byAttribute, bySub *User

	for _, user := range s.Users[userPoolID] {
		if user.signsInWith(pool, value) && (byAttribute == nil || user.olderThan(byAttribute)) {
			byAttribute = user
		}

		if user.Sub == pool.foldName(value) {
			bySub = user
		}
	}

	return cmp.Or(byAttribute, bySub)
}

// olderThan reports whether u was created before other, going by Username when
// both were created at once.
func (u *User) olderThan(other *User) bool {
	return cmp.Or(u.UserCreateDate.Compare(other.UserCreateDate), strings.Compare(u.Username, other.Username)) < 0
}

// signsInWith reports whether value is that of an attribute of u by which pool
// signs users in.
func (u *User) signsInWith(pool *UserPool, value string) bool {
	return slices.ContainsFunc(u.Attributes, func(a UserAttribute) bool {
		return pool.foldName(a.Value) == pool.foldName(value) && slices.Contains(pool.UsernameAttributes, a.Name)
	})
}

// takenLocked reports whether another user than self is stored under value or
// holds it. An address a user has given up but is still stored under stays
// theirs, so that no request naming it can mean someone else. The caller must
// hold s.mu.
func (s *MemoryStorage) takenLocked(userPoolID, value string, self *User) bool {
	stored, holder := s.Users[userPoolID][s.UserPools[userPoolID].foldName(value)], s.holderLocked(userPoolID, value)

	return (stored != nil && stored != self) || (holder != nil && holder != self)
}

// addUserLocked stores a new user, whose Username is the one the request gave.
// In a pool that signs users in by attributes that is the value of one, and
// Cognito names the user by their sub. takeAliases lets a verified address or
// number of the user be had from another. The caller must hold s.mu.
func (s *MemoryStorage) addUserLocked(pool *UserPool, user *User, takeAliases bool) error {
	if err := user.storeUsernameAttribute(pool); err != nil {
		return err
	}

	if err := pool.checkAliasForm(user.Username); err != nil {
		return err
	}

	if s.usernameTakenLocked(user) {
		return usernameExists()
	}

	if err := s.claimAliasesLocked(pool, user, nil, user.Attributes, takeAliases); err != nil {
		return err
	}

	user.Username = pool.foldName(user.Username)
	if len(pool.UsernameAttributes) > 0 {
		user.Username = user.Sub
	}

	s.Users[user.UserPoolID][user.Username] = user

	s.saveLocked()

	return nil
}

// usernameExists returns the error of a request for a user whom the pool has
// already.
func usernameExists() error {
	return &ServiceError{Code: errUsernameExists, Message: "User already exists"}
}

// usernameTakenLocked reports whether the username of a new user, or one of the
// attributes they would sign in with, is taken. The caller must hold s.mu.
func (s *MemoryStorage) usernameTakenLocked(user *User) bool {
	if s.takenLocked(user.UserPoolID, user.Username, user) {
		return true
	}

	pool := s.UserPools[user.UserPoolID]

	return pool != nil && slices.ContainsFunc(user.Attributes, func(a UserAttribute) bool {
		return slices.Contains(pool.UsernameAttributes, a.Name) && s.takenLocked(user.UserPoolID, a.Value, user)
	})
}
