package cognito

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/storage"
)

// Error codes.
const (
	errUserPoolNotFound       = "ResourceNotFoundException"
	errUserPoolClientNotFound = "ResourceNotFoundException"
	errUserNotFound           = "UserNotFoundException"
	errUsernameExists         = "UsernameExistsException"
	errNotAuthorized          = "NotAuthorizedException"
	errInvalidParameter       = "InvalidParameterException"
	errCodeMismatch           = "CodeMismatchException"
	errUserNotConfirmed       = "UserNotConfirmedException"
	errPasswordResetRequired  = "PasswordResetRequiredException"

	msgUserPoolNotFound = "User pool not found"
	msgUserNotFound     = "User not found"
	msgWrongPassword    = "Incorrect username or password"
	msgCodeMismatch     = "Invalid verification code provided, please try again."
	// confirmationCode is the code wherever Cognito would send one: kumo sends
	// no mail, so a user has no way to learn another.
	confirmationCode = "123456"
)

// Default values.
const defaultMfaConfiguration = "OFF"

// Storage defines the Cognito storage interface.
type Storage interface {
	// User Pool operations.
	CreateUserPool(ctx context.Context, req *CreateUserPoolRequest) (*UserPool, error)
	UpdateUserPool(ctx context.Context, req *UpdateUserPoolRequest) (*UserPool, error)
	GetUserPool(ctx context.Context, userPoolID string) (*UserPool, error)
	ListUserPools(ctx context.Context, maxResults int32, nextToken string) ([]*UserPool, string, error)
	DeleteUserPool(ctx context.Context, userPoolID string) error
	TagUserPool(ctx context.Context, arn string, tags map[string]string) error
	UntagUserPool(ctx context.Context, arn string, keys []string) error
	UserPoolTags(ctx context.Context, arn string) (map[string]string, error)
	AddCustomAttributes(ctx context.Context, userPoolID string, attributes []SchemaAttributeOutput) error

	// User Pool Client operations.
	CreateUserPoolClient(ctx context.Context, req *CreateUserPoolClientRequest) (*UserPoolClient, error)
	GetUserPoolClient(ctx context.Context, userPoolID, clientID string) (*UserPoolClient, error)
	UpdateUserPoolClient(ctx context.Context, req *UpdateUserPoolClientRequest) (*UserPoolClient, error)
	ListUserPoolClients(ctx context.Context, userPoolID string, maxResults int32, nextToken string) ([]*UserPoolClient, string, error)
	DeleteUserPoolClient(ctx context.Context, userPoolID, clientID string) error

	// User operations.
	AdminCreateUser(ctx context.Context, req *AdminCreateUserRequest) (*User, error)
	AdminGetUser(ctx context.Context, userPoolID, username string) (*User, error)
	AdminDeleteUser(ctx context.Context, userPoolID, username string) error
	AdminSetUserPassword(ctx context.Context, req *AdminSetUserPasswordRequest) error
	ChangeUserAttributes(ctx context.Context, userPoolID, username string, changes []UserAttributeInput) error
	ChangeOwnAttributes(ctx context.Context, accessToken string, changes []UserAttributeInput) error
	TokenUser(ctx context.Context, accessToken string) (*User, error)
	DeleteTokenUser(ctx context.Context, accessToken string) error
	SendAttributeCode(ctx context.Context, accessToken, name string) (*CodeDeliveryDetails, error)
	VerifyAttribute(ctx context.Context, accessToken, name, code string) error
	ChangePassword(ctx context.Context, accessToken, previous, proposed string) error
	GlobalSignOut(ctx context.Context, accessToken string) error
	AdminUserGlobalSignOut(ctx context.Context, userPoolID, username string) error
	AdminResetUserPassword(ctx context.Context, userPoolID, username string, send bool) error
	AdminConfirmSignUp(ctx context.Context, userPoolID, username string) error
	AdminSetUserEnabled(ctx context.Context, userPoolID, username string, enabled bool) error
	RevokeToken(ctx context.Context, clientID, clientSecret, token string) error
	ListUsers(ctx context.Context, userPoolID string, limit int32, paginationToken string, filter ...string) ([]*User, string, error)

	// Domain operations.
	CreateUserPoolDomain(ctx context.Context, req *UserPoolDomainRequest) (*UserPool, error)
	UpdateUserPoolDomain(ctx context.Context, req *UserPoolDomainRequest) (*UserPool, error)
	DeleteUserPoolDomain(ctx context.Context, userPoolID, domain string) error
	FindUserPoolByDomain(ctx context.Context, domain string) (*UserPool, bool)

	// Group operations.
	CreateGroup(ctx context.Context, req *GroupRequest) (*Group, error)
	GetGroup(ctx context.Context, userPoolID, name string) (*Group, error)
	UpdateGroup(ctx context.Context, req *GroupRequest) (*Group, error)
	DeleteGroup(ctx context.Context, userPoolID, name string) error
	ListGroups(ctx context.Context, userPoolID string, limit int32, nextToken string) ([]*Group, string, error)
	SetGroupMembership(ctx context.Context, req *GroupMembershipRequest, member bool) error
	ListGroupsForUser(ctx context.Context, userPoolID, username string, limit int32, nextToken string) ([]*Group, string, error)
	ListUsersInGroup(ctx context.Context, userPoolID, name string, limit int32, nextToken string) ([]*User, string, error)

	// Authentication operations.
	SignUp(ctx context.Context, req *SignUpRequest) (*User, error)
	ConfirmSignUp(ctx context.Context, clientID, username, code string, takeAlias ...bool) error
	ResendConfirmationCode(ctx context.Context, clientID, username string) (*CodeDeliveryDetails, error)
	ForgotPassword(ctx context.Context, clientID, username string) (*CodeDeliveryDetails, error)
	ConfirmForgotPassword(ctx context.Context, clientID, username, code, password string) error
	// Authenticate verifies the username/password for the client and returns
	// the resolved user, pool, and client. It ensures the pool has a signing
	// key and the user has a stable sub. Token signing is done by the caller
	// (the handler), which knows the request host needed for the issuer.
	Authenticate(ctx context.Context, clientID, username, password string) (*AuthContext, error)
	// RefreshAuth is Authenticate with a refresh token in place of the
	// username and password.
	RefreshAuth(ctx context.Context, clientID, token string) (*AuthContext, error)
	// StartSRP is the first step of Authenticate without the password being
	// sent: it returns a challenge, and RespondToChallenge takes the answer.
	StartSRP(ctx context.Context, clientID, username, clientValue string) (*AuthContext, error)
	RespondToChallenge(
		ctx context.Context, clientID string, name ChallengeNameType, session string, responses map[string]string,
	) (*AuthContext, error)

	// SigningPublicKey returns the pool's RSA public key and key id for JWKS
	// publication, lazily generating the signing key on first use.
	SigningPublicKey(ctx context.Context, userPoolID string) (*rsa.PublicKey, string, error)

	// MFA configuration operations.
	GetUserPoolMfaConfig(ctx context.Context, userPoolID string) (*MfaConfig, error)
	SetUserPoolMfaConfig(ctx context.Context, userPoolID string, config *MfaConfig) error

	// Helper operations.
	GetUserPoolByClientID(ctx context.Context, clientID string) (*UserPool, error)
	GetUserPoolClientByID(ctx context.Context, clientID string) (*UserPoolClient, error)
}

// Option is a configuration option for MemoryStorage.
type Option func(*MemoryStorage)

// WithDataDir enables persistent storage in the specified directory.
func WithDataDir(dir string) Option {
	return func(s *MemoryStorage) {
		s.dataDir = dir
	}
}

// Compile-time interface checks.
var (
	_ json.Marshaler   = (*MemoryStorage)(nil)
	_ json.Unmarshaler = (*MemoryStorage)(nil)
)

// MemoryStorage implements Storage with in-memory data.
type MemoryStorage struct {
	mu              sync.RWMutex                `json:"-"`
	UserPools       map[string]*UserPool        `json:"userPools"`
	UserPoolClients map[string]*UserPoolClient  `json:"userPoolClients"`
	Users           map[string]map[string]*User `json:"users"`         // userPoolID -> username -> User
	MfaConfigs      map[string]*MfaConfig       `json:"mfaConfigs"`    // userPoolID -> MfaConfig
	RefreshTokens   map[string]refreshGrant     `json:"refreshTokens"` // token -> refreshGrant
	// Groups holds the groups of each pool by name.
	Groups     map[string]map[string]*Group `json:"groups"`
	challenges map[string]*pendingChallenge
	dataDir    string
}

// NewMemoryStorage creates a new MemoryStorage.
func NewMemoryStorage(opts ...Option) *MemoryStorage {
	s := &MemoryStorage{
		UserPools:       make(map[string]*UserPool),
		UserPoolClients: make(map[string]*UserPoolClient),
		Users:           make(map[string]map[string]*User),
		MfaConfigs:      make(map[string]*MfaConfig),
		RefreshTokens:   make(map[string]refreshGrant),
		Groups:          make(map[string]map[string]*Group),
		challenges:      make(map[string]*pendingChallenge),
	}
	for _, o := range opts {
		o(s)
	}

	if s.dataDir != "" {
		_ = storage.Load(s.dataDir, "cognito-idp", s)
	}

	return s
}

// MarshalJSON serializes the storage state to JSON.
func (s *MemoryStorage) MarshalJSON() ([]byte, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	type Alias MemoryStorage

	data, err := json.Marshal(&struct{ *Alias }{Alias: (*Alias)(s)})
	if err != nil {
		return nil, fmt.Errorf("failed to marshal: %w", err)
	}

	return data, nil
}

// UnmarshalJSON restores the storage state from JSON.
func (s *MemoryStorage) UnmarshalJSON(data []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	type Alias MemoryStorage

	aux := &struct{ *Alias }{Alias: (*Alias)(s)}

	if err := json.Unmarshal(data, aux); err != nil {
		return fmt.Errorf("failed to unmarshal: %w", err)
	}

	if s.UserPools == nil {
		s.UserPools = make(map[string]*UserPool)
	}

	if s.UserPoolClients == nil {
		s.UserPoolClients = make(map[string]*UserPoolClient)
	}

	if s.Users == nil {
		s.Users = make(map[string]map[string]*User)
	}

	if s.MfaConfigs == nil {
		s.MfaConfigs = make(map[string]*MfaConfig)
	}

	if s.RefreshTokens == nil {
		s.RefreshTokens = make(map[string]refreshGrant)
	}

	if s.Groups == nil {
		s.Groups = make(map[string]map[string]*Group)
	}

	for poolID := range s.UserPools {
		if s.Users[poolID] == nil {
			s.Users[poolID] = make(map[string]*User)
		}
	}

	s.adoptEarlierMfaLocked()

	for _, client := range s.UserPoolClients {
		client.adoptEarlierTokenValidity()
	}

	for _, users := range s.Users {
		for _, user := range users {
			user.adoptEarlierRecord()
		}
	}

	return nil
}

// saveLocked persists the current state to disk while the caller holds the lock.
func (s *MemoryStorage) saveLocked() {
	if s.dataDir == "" {
		return
	}

	storage.ScheduleSave(s.dataDir, "cognito-idp", s.MarshalJSON)
}

// Close saves the storage state to disk if persistence is enabled.
func (s *MemoryStorage) Close() error {
	if s.dataDir == "" {
		return nil
	}

	if err := storage.Save(s.dataDir, "cognito-idp", s); err != nil {
		return fmt.Errorf("failed to save: %w", err)
	}

	return nil
}

// CreateUserPool creates a new user pool.
func (s *MemoryStorage) CreateUserPool(_ context.Context, req *CreateUserPoolRequest) (*UserPool, error) {
	if err := checkSchema(req.Schema); err != nil {
		return nil, err
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	id := strings.ReplaceAll(uuid.New().String(), "-", "")[:9]
	poolID := fmt.Sprintf("%s_%s", req.Region, id)
	now := time.Now()

	pool := &UserPool{
		ID:               poolID,
		Name:             req.PoolName,
		Status:           UserPoolStatusEnabled,
		CreationDate:     now,
		LastModifiedDate: now,
		// How users sign in is decided when a pool is created, for good.
		UsernameAttributes:    req.UsernameAttributes,
		UsernameConfiguration: req.UsernameConfiguration,
		Schema:                declaredAttributes(req.Schema),
		AliasAttributes:       req.AliasAttributes,
	}
	pool.configure(&req.UserPoolSettings)

	s.UserPools[poolID] = pool
	s.Users[poolID] = make(map[string]*User)

	s.saveLocked()

	return pool, nil
}

// UpdateUserPool replaces the settings of a pool with those of req, in which one
// that is left out takes its default, as Cognito does. The name stays unless req
// gives another.
func (s *MemoryStorage) UpdateUserPool(_ context.Context, req *UpdateUserPoolRequest) (*UserPool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stored, ok := s.UserPools[req.UserPoolID]
	if !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	// A response may still be being made from the stored pool.
	updated := *stored
	pool := &updated

	pool.configure(&req.UserPoolSettings)
	pool.Name = cmp.Or(req.PoolName, pool.Name)
	pool.LastModifiedDate = time.Now()
	s.UserPools[pool.ID] = pool
	s.repeatMfaLocked(pool)

	s.saveLocked()

	return pool, nil
}

// GetUserPool retrieves a user pool by ID.
func (s *MemoryStorage) GetUserPool(_ context.Context, userPoolID string) (*UserPool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pool, ok := s.UserPools[userPoolID]
	if !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	return pool, nil
}

// ListUserPools lists all user pools, ordered by ID so that a rename does not
// move a pool between pages.
func (s *MemoryStorage) ListUserPools(_ context.Context, maxResults int32, nextToken string) ([]*UserPool, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pools := make([]*UserPool, 0, len(s.UserPools))

	for _, pool := range s.UserPools {
		pools = append(pools, pool)
	}

	return pageByKey(pools, func(pool *UserPool) string { return pool.ID },
		maxResults, nextToken, "ListUserPools")
}

// DeleteUserPool deletes a user pool.
func (s *MemoryStorage) DeleteUserPool(_ context.Context, userPoolID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, ok := s.UserPools[userPoolID]
	if !ok {
		return &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	if pool.DeletionProtection == deletionProtectionActive {
		return &ServiceError{
			Code:    errInvalidParameter,
			Message: "The user pool cannot be deleted because deletion protection is activated.",
		}
	}

	if pool.Domain != "" || pool.CustomDomain != "" {
		return invalidParameter("User pool cannot be deleted. It has a domain configured that should be deleted first.")
	}

	for clientID, client := range s.UserPoolClients {
		if client.UserPoolID == userPoolID {
			delete(s.UserPoolClients, clientID)
		}
	}

	delete(s.Users, userPoolID)
	delete(s.Groups, userPoolID)
	delete(s.UserPools, userPoolID)

	s.saveLocked()

	return nil
}

// CreateUserPoolClient creates a new user pool client.
func (s *MemoryStorage) CreateUserPoolClient(_ context.Context, req *CreateUserPoolClientRequest) (*UserPoolClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.UserPools[req.UserPoolID]; !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	// A client ID of Cognito is letters and digits.
	clientID := strings.ToLower(rand.Text())
	now := time.Now()

	client := &UserPoolClient{
		ClientID:         clientID,
		ClientName:       req.ClientName,
		UserPoolID:       req.UserPoolID,
		CreationDate:     now,
		LastModifiedDate: now,
	}

	if req.GenerateSecret {
		client.ClientSecret = generateSecret()
	}

	if err := client.configure(&req.UserPoolClientSettings); err != nil {
		return nil, err
	}

	s.UserPoolClients[clientID] = client

	s.saveLocked()

	return client, nil
}

// GetUserPoolClient retrieves a user pool client.
func (s *MemoryStorage) GetUserPoolClient(_ context.Context, userPoolID, clientID string) (*UserPoolClient, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	client, ok := s.UserPoolClients[clientID]
	if !ok || client.UserPoolID != userPoolID {
		return nil, unknownClient(clientID)
	}

	return client, nil
}

// ListUserPoolClients lists the clients of a user pool, ordered by ID.
func (s *MemoryStorage) ListUserPoolClients(_ context.Context, userPoolID string, maxResults int32, nextToken string) ([]*UserPoolClient, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	clients := make([]*UserPoolClient, 0)

	for _, client := range s.UserPoolClients {
		if client.UserPoolID == userPoolID {
			clients = append(clients, client)
		}
	}

	return pageByKey(clients, func(client *UserPoolClient) string { return client.ClientID },
		maxResults, nextToken, "ListUserPoolClients", userPoolID)
}

// DeleteUserPoolClient deletes a user pool client.
func (s *MemoryStorage) DeleteUserPoolClient(_ context.Context, userPoolID, clientID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	client, ok := s.UserPoolClients[clientID]
	if !ok || client.UserPoolID != userPoolID {
		return unknownClient(clientID)
	}

	delete(s.UserPoolClients, clientID)

	s.saveLocked()

	return nil
}

// AdminCreateUser creates a new user.
func (s *MemoryStorage) AdminCreateUser(_ context.Context, req *AdminCreateUserRequest) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, ok := s.UserPools[req.UserPoolID]
	if !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	if req.TemporaryPassword != "" {
		if err := pool.checkPassword(req.TemporaryPassword); err != nil {
			return nil, err
		}
	}

	if req.MessageAction == messageActionResend {
		return s.resendInvitationLocked(pool, req)
	}

	attributes, err := newUserAttributes(req.UserAttributes)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	user := &User{
		Username:         req.Username,
		UserPoolID:       req.UserPoolID,
		Sub:              uuid.New().String(),
		Attributes:       attributes,
		UserCreateDate:   now,
		UserLastModified: now,
		Enabled:          true,
		UserStatus:       UserStatusForceChangePassword,
		Password:         temporaryPasswordFor(pool, req.TemporaryPassword),
	}

	// This sees an address or number that the username is about to replace.
	if s.usernameTakenLocked(user) {
		return nil, usernameExists()
	}

	if err := s.addUserLocked(pool, user, req.ForceAliasCreation); err != nil {
		return nil, err
	}

	return user, nil
}

// AdminGetUser retrieves a user.
func (s *MemoryStorage) AdminGetUser(_ context.Context, userPoolID, username string) (*User, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if _, ok := s.Users[userPoolID]; !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return nil, &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	return user, nil
}

// AdminDeleteUser deletes a user.
func (s *MemoryStorage) AdminDeleteUser(_ context.Context, userPoolID, username string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	users, ok := s.Users[userPoolID]
	if !ok {
		return &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	delete(users, user.Username)

	s.saveLocked()

	return nil
}

// AdminSetUserPassword sets a user's password and transitions the user status.
// Permanent=true confirms the user (CONFIRMED) so AdminInitiateAuth can issue
// signed JWTs; Permanent=false marks the user RESET_REQUIRED so the next sign-in
// must change the password. Strict password-policy validation is out of scope
// for the emulator; only an empty password is rejected.
func (s *MemoryStorage) AdminSetUserPassword(_ context.Context, req *AdminSetUserPasswordRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.Users[req.UserPoolID]; !ok {
		return &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	user := s.userLocked(req.UserPoolID, req.Username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: "User not found"}
	}

	if req.Password == "" {
		return &ServiceError{Code: errInvalidParameter, Message: "password cannot be empty"}
	}

	if err := s.UserPools[req.UserPoolID].checkPassword(req.Password); err != nil {
		return err
	}

	user = s.editUserLocked(user)
	user.Password = req.Password

	if req.Permanent {
		user.UserStatus = UserStatusConfirmed
	} else {
		user.UserStatus = UserStatusForceChangePassword
	}

	user.UserLastModified = time.Now()

	s.saveLocked()

	return nil
}

// ListUsers lists the users of a user pool that filter selects, ordered by
// username. filter holds at most one ListUsers filter; without one, or with an
// empty one, all users are listed. A token continues the listing of the filter
// it was issued for only.
func (s *MemoryStorage) ListUsers(_ context.Context, userPoolID string, limit int32, paginationToken string, filter ...string) ([]*User, string, error) {
	expression := cmp.Or(filter...)

	selected, err := parseUserFilter(expression)
	if err != nil {
		return nil, "", err
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	users, ok := s.Users[userPoolID]
	if !ok {
		return nil, "", &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	result := make([]*User, 0, len(users))

	for _, user := range users {
		if selected.matches(user) {
			result = append(result, user)
		}
	}

	// Without a filter the scope is that of the tokens issued before filtering.
	listing := []string{"ListUsers", userPoolID}
	if expression != "" {
		listing = append(listing, expression)
	}

	return pageByKey(result, func(user *User) string { return user.Username }, limit, paginationToken, listing...)
}

// SignUp registers a new user.
func (s *MemoryStorage) SignUp(_ context.Context, req *SignUpRequest) (*User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var userPoolID string

	for _, client := range s.UserPoolClients {
		if client.ClientID == req.ClientID {
			userPoolID = client.UserPoolID

			break
		}
	}

	if userPoolID == "" {
		return nil, unknownClient(req.ClientID)
	}

	if err := s.UserPools[userPoolID].checkPassword(req.Password); err != nil {
		return nil, err
	}

	attributes, err := newUserAttributes(req.UserAttributes)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	user := &User{
		Username:         req.Username,
		UserPoolID:       userPoolID,
		Sub:              uuid.New().String(),
		Attributes:       attributes,
		UserCreateDate:   now,
		UserLastModified: now,
		Enabled:          true,
		UserStatus:       UserStatusUnconfirmed,
		Password:         req.Password,
	}

	// A username that is an address or number fills that attribute.
	if err := user.storeUsernameAttribute(s.UserPools[userPoolID]); err != nil {
		return nil, err
	}

	if err := s.UserPools[userPoolID].checkRequired(user.Attributes); err != nil {
		return nil, err
	}

	if err := s.addUserLocked(s.UserPools[userPoolID], user, false); err != nil {
		return nil, err
	}

	return user, nil
}

// ConfirmSignUp confirms a user registration. An alias that it verifies and
// another user has is refused, unless takeAlias is set.
func (s *MemoryStorage) ConfirmSignUp(_ context.Context, clientID, username, code string, takeAlias ...bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	var userPoolID string

	for _, client := range s.UserPoolClients {
		if client.ClientID == clientID {
			userPoolID = client.UserPoolID

			break
		}
	}

	if userPoolID == "" {
		return unknownClient(clientID)
	}

	user := s.userLocked(userPoolID, username)
	if user == nil {
		return &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	if user.UserStatus != UserStatusUnconfirmed {
		return &ServiceError{
			Code:    errNotAuthorized,
			Message: "User cannot be confirmed. Current status is " + string(user.UserStatus),
		}
	}

	if code != confirmationCode {
		return &ServiceError{Code: errCodeMismatch, Message: msgCodeMismatch}
	}

	return s.confirmLocked(user, slices.Contains(takeAlias, true))
}

// confirmLocked confirms a user who gave the code of their sign-up, which shows
// that the address or number it went to is theirs. The caller must hold s.mu.
func (s *MemoryStorage) confirmLocked(user *User, takeAlias bool) error {
	attributes := user.Attributes

	if pool := s.UserPools[user.UserPoolID]; pool != nil {
		if name := pool.codeAttribute(attributes); name != "" {
			attributes = setAttribute(slices.Clone(attributes), name+verifiedSuffix, verified)
		}

		if err := s.claimAliasesLocked(pool, user, user.Attributes, attributes, takeAlias); err != nil {
			return err
		}
	}

	user = s.editUserLocked(user)
	user.UserStatus = UserStatusConfirmed
	user.UserLastModified = time.Now()
	user.Attributes = attributes

	s.saveLocked()

	return nil
}

// AuthContext carries the entities resolved by a successful authentication.
// The handler uses these to sign the JWTs.
type AuthContext struct {
	User   *User
	Pool   *UserPool
	Client *UserPoolClient
	// AuthTime is when the user gave their password.
	AuthTime time.Time
	// RefreshToken is the one to give out, or "" when the request had one.
	RefreshToken string
	// EventID names the sign-in, by which its tokens can be revoked.
	EventID string
	// Groups are those of the user when the tokens are signed.
	Groups []*Group
	// Challenge is set when the user is not signed in yet.
	Challenge *Challenge
}

// Authenticate verifies the username/password for the client and returns the
// resolved user, pool, and client.
func (s *MemoryStorage) Authenticate(_ context.Context, clientID, username, password string) (*AuthContext, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	client, pool, user, err := s.signingInLocked(clientID, username)
	if err != nil {
		return nil, err
	}

	if err := user.checkPasswordSet(); err != nil {
		return nil, err
	}

	// Earlier versions saved users without a password, whom none signs in as.
	if password == "" || user.Password != password {
		return nil, &ServiceError{Code: errNotAuthorized, Message: msgWrongPassword}
	}

	return s.signInLocked(client, pool, user)
}

// unknownClient returns the error for a request that names no client.
func unknownClient(clientID string) error {
	return &ServiceError{Code: errUserPoolClientNotFound, Message: "User pool client " + clientID + " does not exist."}
}

// signingInLocked returns the client, its pool and the user who signs in with it
// as username. The caller must hold s.mu.
func (s *MemoryStorage) signingInLocked(clientID, username string) (*UserPoolClient, *UserPool, *User, error) {
	client, ok := s.UserPoolClients[clientID]
	if !ok {
		return nil, nil, nil, unknownClient(clientID)
	}

	pool, ok := s.UserPools[client.UserPoolID]
	if !ok {
		return nil, nil, nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	user := s.signInUserLocked(client.UserPoolID, username)
	if user == nil {
		return nil, nil, nil, &ServiceError{Code: errUserNotFound, Message: msgUserNotFound}
	}

	return client, pool, user, nil
}

// signInLocked signs in a user who has shown that they know their password,
// ensuring the pool has a signing key and the user has a stable sub, which state
// that earlier versions saved may not have. The caller must hold s.mu.
func (s *MemoryStorage) signInLocked(client *UserPoolClient, pool *UserPool, user *User) (*AuthContext, error) {
	if err := user.checkEnabled(); err != nil {
		return nil, err
	}

	if user.UserStatus == UserStatusUnconfirmed {
		return nil, &ServiceError{Code: errUserNotConfirmed, Message: "User is not confirmed."}
	}

	// The password may have been reset between the two steps of SRP.
	if err := user.checkPasswordSet(); err != nil {
		return nil, err
	}

	// A temporary password signs a user in only to choose their own.
	if user.UserStatus == UserStatusForceChangePassword {
		return s.challengeNewPasswordLocked(client, pool, user)
	}

	if err := ensureSigningKey(pool); err != nil {
		return nil, err
	}

	if user.Sub == "" {
		user = s.editUserLocked(user)
		user.Sub = uuid.New().String()
	}

	now := time.Now()
	refreshToken := s.grantRefreshLocked(client, user, now)

	s.saveLocked()

	return &AuthContext{
		User: user, Pool: pool, Client: client, AuthTime: now,
		RefreshToken: refreshToken, EventID: s.RefreshTokens[refreshToken].EventID, Groups: s.userGroupsLocked(user),
	}, nil
}

// editUserLocked stores a copy of user in its place and returns it for the
// caller to change. A stored record is never written to, since a response may
// still be being made from it. The caller must hold s.mu.
func (s *MemoryStorage) editUserLocked(user *User) *User {
	edited := *user
	s.Users[user.UserPoolID][user.Username] = &edited

	return &edited
}

// ensureSigningKey lazily generates the pool's RSA signing key on first use.
// Callers must hold the write lock.
func ensureSigningKey(pool *UserPool) error {
	if pool.SigningKey != nil {
		return nil
	}

	key, err := newSigningKey()
	if err != nil {
		return err
	}

	pool.SigningKey = key

	return nil
}

// SigningPublicKey returns the pool's RSA public key and key id for JWKS
// publication, lazily generating the signing key on first use.
func (s *MemoryStorage) SigningPublicKey(_ context.Context, userPoolID string) (*rsa.PublicKey, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, ok := s.UserPools[userPoolID]
	if !ok {
		return nil, "", &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	if pool.SigningKey == nil {
		if err := ensureSigningKey(pool); err != nil {
			return nil, "", err
		}

		s.saveLocked()
	}

	return &pool.SigningKey.PrivateKey.PublicKey, pool.SigningKey.KeyID, nil
}

// GetUserPoolByClientID retrieves a user pool by client ID.
func (s *MemoryStorage) GetUserPoolByClientID(_ context.Context, clientID string) (*UserPool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	client, ok := s.UserPoolClients[clientID]
	if !ok {
		return nil, unknownClient(clientID)
	}

	pool, ok := s.UserPools[client.UserPoolID]
	if !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	return pool, nil
}

// GetUserPoolClientByID retrieves a user pool client by ID.
func (s *MemoryStorage) GetUserPoolClientByID(_ context.Context, clientID string) (*UserPoolClient, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	client, ok := s.UserPoolClients[clientID]
	if !ok {
		return nil, unknownClient(clientID)
	}

	return client, nil
}

// generateSecret generates a random client secret.
func generateSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)

	return base64.StdEncoding.EncodeToString(b)
}

// generateToken generates a random token.
func generateToken() string {
	b := make([]byte, 64)
	_, _ = rand.Read(b)

	return base64.RawURLEncoding.EncodeToString(b)
}

// The forms of a username that is an email address or a phone number.
var (
	emailUsernamePattern = regexp.MustCompile(`^[^\s@]+@[^\s@]+$`)
	phoneUsernamePattern = regexp.MustCompile(`^\+\d+$`)
)

// storeUsernameAttribute stores the username a user signed up with as their
// email or phone_number attribute, according to its form, when the pool signs
// users in by that attribute. Another value the request gave for the attribute
// is replaced, along with what it said about that value being verified. In a pool
// that signs users in by attributes, a username in the form of none of them is an
// error.
func (u *User) storeUsernameAttribute(pool *UserPool) error {
	if len(pool.UsernameAttributes) == 0 {
		return nil
	}

	name := usernameAttributeName(u.Username)
	if !slices.Contains(pool.UsernameAttributes, name) {
		return &ServiceError{
			Code:    errInvalidParameter,
			Message: "Username should be in the form of " + strings.Join(pool.UsernameAttributes, " or "),
		}
	}

	own := UserAttribute{Name: name, Value: u.Username}
	if !slices.Contains(u.Attributes, own) {
		u.Attributes = slices.DeleteFunc(u.Attributes, func(a UserAttribute) bool {
			return a.Name == name || a.Name == name+verifiedSuffix
		})
		u.Attributes = append(u.Attributes, own)
	}

	return nil
}

// newUserAttributes returns the attributes that a request gives a new user.
// Cognito gives each user their sub, which no request chooses.
func newUserAttributes(inputs []UserAttributeInput) ([]UserAttribute, error) {
	if inputs == nil {
		return nil, nil
	}

	attributes := make([]UserAttribute, len(inputs))

	for i, input := range inputs {
		if input.Name == attrNameSub {
			return nil, invalidParameter("Cannot change the immutable attribute sub")
		}

		attributes[i] = UserAttribute(input)
	}

	return attributes, nil
}

// adoptEarlierRecord rewrites what earlier versions saved differently: they
// marked a temporary password RESET_REQUIRED, and kept among the attributes a
// sub that a request chose, which was not always the one of the user.
func (u *User) adoptEarlierRecord() {
	if u.UserStatus == UserStatusResetRequired && !u.ResetDemanded {
		u.UserStatus = UserStatusForceChangePassword
	}

	u.Sub = cmp.Or(u.Sub, userAttributeValue(u.Attributes, attrNameSub))
	u.Attributes = setAttribute(u.Attributes, attrNameSub, "")
}

// GetUserPoolMfaConfig retrieves the MFA configuration for a user pool.
func (s *MemoryStorage) GetUserPoolMfaConfig(_ context.Context, userPoolID string) (*MfaConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	pool, ok := s.UserPools[userPoolID]
	if !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	var config MfaConfig
	if factors := s.MfaConfigs[userPoolID]; factors != nil {
		config = *factors
	}

	config.MfaConfiguration = cmp.Or(pool.MFAConfiguration, defaultMfaConfiguration)

	return &config, nil
}

// SetUserPoolMfaConfig sets the MFA configuration for a user pool.
func (s *MemoryStorage) SetUserPoolMfaConfig(_ context.Context, userPoolID string, config *MfaConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	stored, ok := s.UserPools[userPoolID]
	if !ok {
		return &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	// Whether MFA is on is a setting of the pool, which the configuration
	// repeats.
	pool := *stored
	pool.MFAConfiguration = config.MfaConfiguration
	pool.LastModifiedDate = time.Now()
	s.UserPools[userPoolID] = &pool
	s.MfaConfigs[userPoolID] = config

	s.saveLocked()

	return nil
}

// convertLambdaConfigInputToLambdaConfig converts LambdaConfigInput to LambdaConfig.
func convertLambdaConfigInputToLambdaConfig(input *LambdaConfigInput) *LambdaConfig {
	if input == nil {
		return nil
	}

	return &LambdaConfig{
		PreSignUp:               input.PreSignUp,
		CustomMessage:           input.CustomMessage,
		PostConfirmation:        input.PostConfirmation,
		PreAuthentication:       input.PreAuthentication,
		PostAuthentication:      input.PostAuthentication,
		DefineAuthChallenge:     input.DefineAuthChallenge,
		CreateAuthChallenge:     input.CreateAuthChallenge,
		VerifyAuthChallengeResp: input.VerifyAuthChallengeResp,
		PreTokenGeneration:      input.PreTokenGeneration,
		UserMigration:           input.UserMigration,
	}
}

func convertAdminCreateUserConfigInput(input *AdminCreateUserConfigInput) *AdminCreateUserConfig {
	if input == nil {
		return nil
	}

	return &AdminCreateUserConfig{AllowAdminCreateUserOnly: input.AllowAdminCreateUserOnly}
}
