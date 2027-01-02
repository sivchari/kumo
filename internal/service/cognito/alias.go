package cognito

import (
	"cmp"
	"slices"
	"time"
)

const attrNamePreferredUsername = "preferred_username"

// aliases returns those of attributes that a user signs in to the pool with
// besides their username: its alias attributes, of which an email address or
// phone number counts only once verified.
func (p *UserPool) aliases(attributes []UserAttribute) []UserAttribute {
	if p == nil {
		return nil
	}

	return slices.DeleteFunc(slices.Clone(attributes), func(a UserAttribute) bool {
		return !slices.Contains(p.AliasAttributes, a.Name) ||
			a.Name != attrNamePreferredUsername && userAttributeValue(attributes, a.Name+verifiedSuffix) != verified
	})
}

// hasAlias reports whether attributes give a user the alias.
func (p *UserPool) hasAlias(attributes []UserAttribute, alias UserAttribute) bool {
	return slices.ContainsFunc(p.aliases(attributes), func(a UserAttribute) bool {
		return a.Name == alias.Name && p.foldName(a.Value) == p.foldName(alias.Value)
	})
}

// checkAliasForm refuses a username that could be taken for an alias of the
// pool.
func (p *UserPool) checkAliasForm(username string) error {
	name := usernameAttributeName(username)
	if p == nil || !slices.Contains(p.AliasAttributes, name) {
		return nil
	}

	form := "email"
	if name == attrNamePhoneNumber {
		form = "phone number"
	}

	return invalidParameter("Username cannot be of " + form + " format, since user pool is configured for " + form + " alias.")
}

// aliasHolderLocked returns the user of the pool who signs in with value as an
// alias, or nil. Of several, as data saved by earlier versions can have, the
// oldest is returned. The caller must hold s.mu.
func (s *MemoryStorage) aliasHolderLocked(pool *UserPool, value string) *User {
	// Looking through every user is for the pools that have aliases only.
	if len(pool.AliasAttributes) == 0 {
		return nil
	}

	var holder *User

	for _, user := range s.Users[pool.ID] {
		holds := slices.ContainsFunc(pool.aliases(user.Attributes), func(a UserAttribute) bool {
			return pool.foldName(a.Value) == pool.foldName(value)
		})
		if holds && (holder == nil || user.olderThan(holder)) {
			holder = user
		}
	}

	return holder
}

// claimAliasesLocked lets user, whose attributes go from before to after, have
// the aliases that they gain. One that another user has is refused, unless it
// is an address or number and take is set, which leaves theirs unverified.
// Nothing changes when a claim is refused. The caller must hold s.mu.
func (s *MemoryStorage) claimAliasesLocked(pool *UserPool, user *User, before, after []UserAttribute, take bool) error {
	type holding struct {
		user *User
		name string
	}

	var held []holding

	for _, alias := range pool.aliases(after) {
		if pool.hasAlias(before, alias) {
			continue
		}

		for _, other := range s.Users[pool.ID] {
			if other.Username == user.Username || !pool.hasAlias(other.Attributes, alias) {
				continue
			}

			if !take || alias.Name == attrNamePreferredUsername {
				return &ServiceError{Code: errAliasExists, Message: "An account with the given " + alias.Name + " already exists."}
			}

			held = append(held, holding{user: other, name: alias.Name})
		}
	}

	for _, taken := range held {
		// Their record may have been replaced on giving up another alias.
		released := s.editUserLocked(cmp.Or(s.Users[pool.ID][taken.user.Username], taken.user))
		released.Attributes = setAttribute(slices.Clone(released.Attributes), taken.name+verifiedSuffix, unverified)
		released.UserLastModified = time.Now()
	}

	return nil
}
