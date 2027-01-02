package iam

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxSSHPublicKeysPerUser = 5
	maxSSHPublicKeyLength   = 16384
	minRSAKeyBits           = 2048
	sshPublicKeysScope      = "ssh-public-keys:"

	errDuplicateSSHPublicKey         = "DuplicateSSHPublicKey"
	errInvalidPublicKey              = "InvalidPublicKey"
	errUnrecognizedPublicKeyEncoding = "UnrecognizedPublicKeyEncoding"

	sshEncodingSSH = "SSH"
	sshEncodingPEM = "PEM"
)

// SSHPublicKey is a public key a user signs in to CodeCommit with.
type SSHPublicKey struct {
	UserName    string `xml:"UserName"`
	ID          string `xml:"SSHPublicKeyId"`
	Fingerprint string `xml:"Fingerprint"`
	// Body is the key in ssh-rsa form, without a comment.
	Body       string    `xml:"SSHPublicKeyBody"`
	Status     string    `xml:"Status"`
	UploadDate time.Time `xml:"UploadDate"`
}

// SSHPublicKeyMetadata is an SSHPublicKey as listings report it.
type SSHPublicKeyMetadata struct {
	UserName   string    `xml:"UserName"`
	ID         string    `xml:"SSHPublicKeyId"`
	Status     string    `xml:"Status"`
	UploadDate time.Time `xml:"UploadDate"`
}

// SSHPublicKeyResult holds one SSH public key.
type SSHPublicKeyResult struct {
	SSHPublicKey SSHPublicKey `xml:"SSHPublicKey"`
}

// UploadSSHPublicKeyResponse represents an UploadSSHPublicKey response.
type UploadSSHPublicKeyResponse struct {
	UploadSSHPublicKeyResult SSHPublicKeyResult `xml:"UploadSSHPublicKeyResult"`
	ResponseMetadata         ResponseMetadata   `xml:"ResponseMetadata"`
}

// GetSSHPublicKeyResponse represents a GetSSHPublicKey response.
type GetSSHPublicKeyResponse struct {
	GetSSHPublicKeyResult SSHPublicKeyResult `xml:"GetSSHPublicKeyResult"`
	ResponseMetadata      ResponseMetadata   `xml:"ResponseMetadata"`
}

// ListSSHPublicKeysResult is one page of the SSH public keys of a user.
type ListSSHPublicKeysResult struct {
	SSHPublicKeys Members[SSHPublicKeyMetadata] `xml:"SSHPublicKeys"`
	IsTruncated   bool                          `xml:"IsTruncated"`
	Marker        string                        `xml:"Marker,omitempty"`
}

// ListSSHPublicKeysResponse represents a ListSSHPublicKeys response.
type ListSSHPublicKeysResponse struct {
	ListSSHPublicKeysResult ListSSHPublicKeysResult `xml:"ListSSHPublicKeysResult"`
	ResponseMetadata        ResponseMetadata        `xml:"ResponseMetadata"`
}

// UpdateSSHPublicKeyResponse represents an UpdateSSHPublicKey response.
type UpdateSSHPublicKeyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteSSHPublicKeyResponse represents a DeleteSSHPublicKey response.
type DeleteSSHPublicKeyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

func noSuchSSHPublicKey(id string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The Public Key with id %s cannot be found.", id)}
}

// sshKeyLocked returns the user and the position of its key; the caller must
// hold s.mu.
func (s *MemoryStorage) sshKeyLocked(userName, id string) (*User, int, error) {
	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, 0, err
	}

	i := slices.IndexFunc(user.SSHPublicKeys, func(k SSHPublicKey) bool { return k.ID == id })
	if i < 0 {
		return nil, 0, noSuchSSHPublicKey(id)
	}

	return user, i, nil
}

// UploadSSHPublicKey adds a key, given by its ssh-rsa form and fingerprint, to
// a user.
func (s *MemoryStorage) UploadSSHPublicKey(_ context.Context, userName, body, fingerprint string) (*SSHPublicKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	if slices.ContainsFunc(user.SSHPublicKeys, func(k SSHPublicKey) bool { return k.Fingerprint == fingerprint }) {
		return nil, &Error{Code: errDuplicateSSHPublicKey, Message: "The SSH public key is already associated with the specified IAM user."}
	}

	if len(user.SSHPublicKeys) >= maxSSHPublicKeysPerUser {
		return nil, &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for SSHPublicKeysPerUser: %d", maxSSHPublicKeysPerUser),
		}
	}

	key := SSHPublicKey{
		UserName:    user.UserName,
		ID:          generateID("APKA"),
		Fingerprint: fingerprint,
		Body:        body,
		Status:      accessKeyActive,
		UploadDate:  time.Now().UTC(),
	}
	user.SSHPublicKeys = append(user.SSHPublicKeys, key)

	s.saveLocked()

	return &key, nil
}

// GetSSHPublicKey returns one key of a user.
func (s *MemoryStorage) GetSSHPublicKey(_ context.Context, userName, id string) (*SSHPublicKey, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, i, err := s.sshKeyLocked(userName, id)
	if err != nil {
		return nil, err
	}

	key := user.SSHPublicKeys[i]
	key.UserName = user.UserName

	return &key, nil
}

// ListSSHPublicKeys lists the keys of a user in ID order.
func (s *MemoryStorage) ListSSHPublicKeys(_ context.Context, userName string, page PageRequest) ([]SSHPublicKeyMetadata, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	name, user, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	keys := make([]SSHPublicKeyMetadata, 0, len(user.SSHPublicKeys))
	for _, k := range user.SSHPublicKeys {
		keys = append(keys, SSHPublicKeyMetadata{UserName: user.UserName, ID: k.ID, Status: k.Status, UploadDate: k.UploadDate})
	}

	id := func(k SSHPublicKeyMetadata) string { return k.ID }

	slices.SortFunc(keys, func(a, b SSHPublicKeyMetadata) int { return strings.Compare(a.ID, b.ID) })

	return paginate(keys, id, sshPublicKeysScope+name, page, false)
}

// UpdateSSHPublicKey sets the status of a key.
func (s *MemoryStorage) UpdateSSHPublicKey(_ context.Context, userName, id, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, i, err := s.sshKeyLocked(userName, id)
	if err != nil {
		return err
	}

	user.SSHPublicKeys[i].Status = status

	s.saveLocked()

	return nil
}

// DeleteSSHPublicKey removes a key from a user.
func (s *MemoryStorage) DeleteSSHPublicKey(_ context.Context, userName, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, i, err := s.sshKeyLocked(userName, id)
	if err != nil {
		return err
	}

	user.SSHPublicKeys = slices.Delete(user.SSHPublicKeys, i, i+1)

	s.saveLocked()

	return nil
}

// parseSSHPublicKey reads an RSA public key in ssh-rsa or PEM form.
func parseSSHPublicKey(body string) (ssh.PublicKey, bool) {
	var (
		key ssh.PublicKey
		err error
	)

	if block, _ := pem.Decode([]byte(body)); block != nil {
		var parsed any

		if parsed, err = x509.ParsePKIXPublicKey(block.Bytes); err != nil {
			parsed, err = x509.ParsePKCS1PublicKey(block.Bytes)
		}

		if err == nil {
			key, err = ssh.NewPublicKey(parsed)
		}
	} else {
		key, _, _, _, err = ssh.ParseAuthorizedKey([]byte(body))
	}

	if err != nil {
		return nil, false
	}

	rsaKey, ok := rsaPublicKey(key)

	return key, ok && rsaKey.N.BitLen() >= minRSAKeyBits
}

func rsaPublicKey(key ssh.PublicKey) (*rsa.PublicKey, bool) {
	crypto, ok := key.(ssh.CryptoPublicKey)
	if !ok {
		return nil, false
	}

	rsaKey, ok := crypto.CryptoPublicKey().(*rsa.PublicKey)

	return rsaKey, ok
}

// encodeSSHPublicKey renders a stored ssh-rsa body in the requested encoding.
func encodeSSHPublicKey(body, encoding string) (string, *Error) {
	if encoding == sshEncodingSSH {
		return body, nil
	}

	unrecognized := &Error{Code: errUnrecognizedPublicKeyEncoding, Message: "The public key encoding format is unsupported or unrecognized."}

	key, ok := parseSSHPublicKey(body)
	if !ok {
		return "", unrecognized
	}

	rsaKey, ok := rsaPublicKey(key)
	if !ok {
		return "", unrecognized
	}

	der, err := x509.MarshalPKIXPublicKey(rsaKey)
	if err != nil {
		return "", unrecognized
	}

	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}

// UploadSSHPublicKey handles the UploadSSHPublicKey action.
func (s *Service) UploadSSHPublicKey(w http.ResponseWriter, r *http.Request) {
	userName, body := getFormValue(r, "UserName"), getFormValue(r, "SSHPublicKeyBody")

	var bodyErr *Error

	switch {
	case body == "":
		bodyErr = missingParam("SSHPublicKeyBody")
	case len(body) > maxSSHPublicKeyLength:
		bodyErr = validationFailure("SSHPublicKeyBody", "****", "Member must have length less than or equal to 16384")
	}

	if !checkParams(w, validateName("UserName", userName), bodyErr) {
		return
	}

	parsed, ok := parseSSHPublicKey(body)
	if !ok {
		handleIAMError(w, &Error{Code: errInvalidPublicKey, Message: "The public key is malformed or otherwise invalid."})

		return
	}

	canonical := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(parsed)))

	key, err := s.storage.UploadSSHPublicKey(r.Context(), userName, canonical, ssh.FingerprintLegacyMD5(parsed))
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UploadSSHPublicKeyResponse{
		UploadSSHPublicKeyResult: SSHPublicKeyResult{SSHPublicKey: *key},
		ResponseMetadata:         newMetadata(),
	})
}

// GetSSHPublicKey handles the GetSSHPublicKey action.
func (s *Service) GetSSHPublicKey(w http.ResponseWriter, r *http.Request) {
	userName, id, encoding := getFormValue(r, "UserName"), getFormValue(r, "SSHPublicKeyId"), getFormValue(r, "Encoding")

	var encodingErr *Error

	switch encoding {
	case "":
		encodingErr = missingParam("Encoding")
	case sshEncodingSSH, sshEncodingPEM:
	default:
		encodingErr = validationFailure("Encoding", encoding, "Member must satisfy enum value set: [SSH, PEM]")
	}

	if !checkParams(w, validateName("UserName", userName), validateRequired("SSHPublicKeyId", id), encodingErr) {
		return
	}

	key, err := s.storage.GetSSHPublicKey(r.Context(), userName, id)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	body, encodeErr := encodeSSHPublicKey(key.Body, encoding)
	if !checkParams(w, encodeErr) {
		return
	}

	key.Body = body

	writeIAMXMLResponse(w, GetSSHPublicKeyResponse{
		GetSSHPublicKeyResult: SSHPublicKeyResult{SSHPublicKey: *key},
		ResponseMetadata:      newMetadata(),
	})
}

// ListSSHPublicKeys handles the ListSSHPublicKeys action.
func (s *Service) ListSSHPublicKeys(w http.ResponseWriter, r *http.Request) {
	userName, page, ok := s.userListParams(w, r)
	if !ok {
		return
	}

	keys, info, err := s.storage.ListSSHPublicKeys(r.Context(), userName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListSSHPublicKeysResponse{
		ListSSHPublicKeysResult: ListSSHPublicKeysResult{
			SSHPublicKeys: Members[SSHPublicKeyMetadata]{Items: keys}, IsTruncated: info.IsTruncated, Marker: info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// UpdateSSHPublicKey handles the UpdateSSHPublicKey action.
func (s *Service) UpdateSSHPublicKey(w http.ResponseWriter, r *http.Request) {
	userName, id, status := getFormValue(r, "UserName"), getFormValue(r, "SSHPublicKeyId"), getFormValue(r, "Status")
	if !checkParams(w, validateName("UserName", userName), validateRequired("SSHPublicKeyId", id), validateStatus(status)) {
		return
	}

	if err := s.storage.UpdateSSHPublicKey(r.Context(), userName, id, status); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateSSHPublicKeyResponse{ResponseMetadata: newMetadata()})
}

// DeleteSSHPublicKey handles the DeleteSSHPublicKey action.
func (s *Service) DeleteSSHPublicKey(w http.ResponseWriter, r *http.Request) {
	userName, id := getFormValue(r, "UserName"), getFormValue(r, "SSHPublicKeyId")
	if !checkParams(w, validateName("UserName", userName), validateRequired("SSHPublicKeyId", id)) {
		return
	}

	if err := s.storage.DeleteSSHPublicKey(r.Context(), userName, id); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteSSHPublicKeyResponse{ResponseMetadata: newMetadata()})
}
