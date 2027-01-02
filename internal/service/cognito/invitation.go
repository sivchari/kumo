package cognito

import (
	"cmp"
	"time"
)

const (
	// messageActionResend is the MessageAction of AdminCreateUser that invites
	// an existing user again.
	messageActionResend = "RESEND"
	// messageActionSuppress is the MessageAction that sends the user nothing.
	messageActionSuppress   = "SUPPRESS"
	errUnsupportedUserState = "UnsupportedUserStateException"
)

// temporaryPasswordFor returns the temporary password that a request gives a
// user of the pool, generating one when it names none.
func temporaryPasswordFor(pool *UserPool, requested string) string {
	return cmp.Or(requested, temporaryPassword(int(pool.passwordPolicy().MinimumLength)))
}

// resendInvitationLocked gives a user who has not chosen a password yet a new
// temporary one, as inviting them again does. The caller must hold s.mu.
func (s *MemoryStorage) resendInvitationLocked(pool *UserPool, req *AdminCreateUserRequest) (*User, error) {
	user := s.userLocked(req.UserPoolID, req.Username)
	if user == nil {
		return nil, &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	if user.UserStatus != UserStatusForceChangePassword {
		return nil, &ServiceError{
			Code:    errUnsupportedUserState,
			Message: "Resend not possible. User status is " + string(user.UserStatus),
		}
	}

	user = s.editUserLocked(user)
	user.Password = temporaryPasswordFor(pool, req.TemporaryPassword)
	user.UserLastModified = time.Now()

	s.saveLocked()

	return user, nil
}
