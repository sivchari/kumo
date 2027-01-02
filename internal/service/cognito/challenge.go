package cognito

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"time"
)

// challengeLifetime is how long a user has to answer a challenge.
const challengeLifetime = 3 * time.Minute

// Challenge is what a user has yet to answer before they are signed in.
type Challenge struct {
	Name       ChallengeNameType
	Session    string
	Parameters map[string]string
}

// pendingChallenge is what the answer to a challenge is checked against. It is
// kept in memory only.
type pendingChallenge struct {
	name     ChallengeNameType
	clientID string
	username string
	sub      string
	expires  time.Time
	// key is the key of an SRP exchange.
	key []byte
}

// isFor reports whether the challenge was sent to the user, and not to someone
// who had the name before them.
func (p *pendingChallenge) isFor(user *User) bool {
	return p.username == user.Username && p.sub == user.Sub
}

// holdChallengeLocked keeps a challenge until it is answered, and drops those
// that have expired. The caller must hold s.mu.
func (s *MemoryStorage) holdChallengeLocked(key string, challenge *pendingChallenge) {
	now := time.Now()

	maps.DeleteFunc(s.challenges, func(_ string, pending *pendingChallenge) bool {
		return now.After(pending.expires)
	})

	s.challenges[key] = challenge
}

// challengeLocked returns the challenge that the client answers. The caller must
// hold s.mu, and delete the challenge once it takes an answer.
func (s *MemoryStorage) challengeLocked(key string, name ChallengeNameType, clientID string) (*pendingChallenge, error) {
	pending, ok := s.challenges[key]
	if !ok || pending.name != name || pending.clientID != clientID || time.Now().After(pending.expires) {
		return nil, invalidSession()
	}

	return pending, nil
}

// invalidSession returns the error for an answer to no challenge of the user.
func invalidSession() error {
	return &ServiceError{Code: errNotAuthorized, Message: "Invalid session for the user."}
}

// RespondToChallenge takes the answer to a challenge.
func (s *MemoryStorage) RespondToChallenge(
	_ context.Context,
	clientID string,
	name ChallengeNameType,
	session string,
	responses map[string]string,
) (*AuthContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	switch name {
	case ChallengePasswordVerifier:
		return s.verifyPasswordLocked(clientID, responses)
	case ChallengeNewPasswordRequired:
		return s.setNewPasswordLocked(clientID, session, responses)
	case ChallengeSMSMFA, ChallengeSoftwareTokenMFA:
	}

	return nil, invalidParameter(fmt.Sprintf("%s is not a challenge that kumo sends", name))
}

// RespondToAuthChallenge handles the RespondToAuthChallenge API.
func (s *Service) RespondToAuthChallenge(w http.ResponseWriter, r *http.Request) {
	var req RespondToAuthChallengeRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	authCtx, err := s.answerChallenge(r.Context(), &req)
	writeAuth(w, r, authCtx, err)
}

// AdminRespondToAuthChallenge handles the AdminRespondToAuthChallenge API.
func (s *Service) AdminRespondToAuthChallenge(w http.ResponseWriter, r *http.Request) {
	var req AdminRespondToAuthChallengeRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	if err := s.checkClientPool(r.Context(), req.ClientID, req.UserPoolID); err != nil {
		handleError(w, err)

		return
	}

	authCtx, err := s.answerChallenge(r.Context(), &RespondToAuthChallengeRequest{
		ChallengeName: req.ChallengeName, ClientID: req.ClientID,
		ChallengeResponses: req.ChallengeResponses, Session: req.Session,
	})
	writeAuth(w, r, authCtx, err)
}

// checkClientPool refuses an administrator's request that names a pool other
// than that of the client.
func (s *Service) checkClientPool(ctx context.Context, clientID, userPoolID string) error {
	client, err := s.storage.GetUserPoolClientByID(ctx, clientID)
	if err != nil {
		return fmt.Errorf("get client: %w", err)
	}

	if client.UserPoolID != userPoolID {
		return unknownClient(clientID)
	}

	return nil
}

// answerChallenge passes the answer to a challenge on to the storage.
func (s *Service) answerChallenge(ctx context.Context, req *RespondToAuthChallengeRequest) (*AuthContext, error) {
	responses := req.ChallengeResponses
	if responses[paramUsername] == "" {
		return nil, invalidParameter("Missing required parameter " + paramUsername)
	}

	if _, err := s.checkClient(ctx, req.ClientID, responses[paramClientHash], responses[paramUsername]); err != nil {
		return nil, err
	}

	authCtx, err := s.storage.RespondToChallenge(ctx, req.ClientID, ChallengeNameType(req.ChallengeName), req.Session, responses)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", req.ChallengeName, err)
	}

	return authCtx, nil
}
