package iam

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	maxSigningCertificatesPerUser = 2
	maxCertificateBodyLength      = 16384
	signingCertificatesScope      = "signing-certificates:"

	errDuplicateCertificate = "DuplicateCertificate"
	errMalformedCertificate = "MalformedCertificate"
)

// SigningCertificate is an X.509 certificate a user signs requests with.
type SigningCertificate struct {
	UserName   string    `xml:"UserName"`
	ID         string    `xml:"CertificateId"`
	Body       string    `xml:"CertificateBody"`
	Status     string    `xml:"Status"`
	UploadDate time.Time `xml:"UploadDate"`
}

// UploadSigningCertificateResult holds the uploaded certificate.
type UploadSigningCertificateResult struct {
	Certificate SigningCertificate `xml:"Certificate"`
}

// UploadSigningCertificateResponse represents an UploadSigningCertificate
// response.
type UploadSigningCertificateResponse struct {
	UploadSigningCertificateResult UploadSigningCertificateResult `xml:"UploadSigningCertificateResult"`
	ResponseMetadata               ResponseMetadata               `xml:"ResponseMetadata"`
}

// ListSigningCertificatesResult is one page of the certificates of a user.
type ListSigningCertificatesResult struct {
	Certificates Members[SigningCertificate] `xml:"Certificates"`
	IsTruncated  bool                        `xml:"IsTruncated"`
	Marker       string                      `xml:"Marker,omitempty"`
}

// ListSigningCertificatesResponse represents a ListSigningCertificates
// response.
type ListSigningCertificatesResponse struct {
	ListSigningCertificatesResult ListSigningCertificatesResult `xml:"ListSigningCertificatesResult"`
	ResponseMetadata              ResponseMetadata              `xml:"ResponseMetadata"`
}

// UpdateSigningCertificateResponse represents an UpdateSigningCertificate
// response.
type UpdateSigningCertificateResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteSigningCertificateResponse represents a DeleteSigningCertificate
// response.
type DeleteSigningCertificateResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// certificateDER returns the certificate a PEM body holds, nil when it is not
// one.
func certificateDER(body string) []byte {
	block, _ := pem.Decode([]byte(body))
	if block == nil {
		return nil
	}

	if _, err := x509.ParseCertificate(block.Bytes); err != nil {
		return nil
	}

	return block.Bytes
}

// signingCertificateLocked returns the user and the position of its
// certificate; the caller must hold s.mu.
func (s *MemoryStorage) signingCertificateLocked(userName, id string) (*User, int, error) {
	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, 0, err
	}

	i := slices.IndexFunc(user.SigningCertificates, func(c SigningCertificate) bool { return c.ID == id })
	if i < 0 {
		return nil, 0, &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("The Certificate with id %s cannot be found.", id)}
	}

	return user, i, nil
}

// UploadSigningCertificate adds a certificate to a user. No two users of the
// account may hold the same one.
func (s *MemoryStorage) UploadSigningCertificate(_ context.Context, userName, body string) (*SigningCertificate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	der := certificateDER(body)

	for _, other := range s.Users {
		if slices.ContainsFunc(other.SigningCertificates, func(c SigningCertificate) bool { return bytes.Equal(certificateDER(c.Body), der) }) {
			return nil, &Error{Code: errDuplicateCertificate, Message: "The certificate is already associated with a user in the account."}
		}
	}

	if len(user.SigningCertificates) >= maxSigningCertificatesPerUser {
		return nil, &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for SigningCertificatesPerUser: %d", maxSigningCertificatesPerUser),
		}
	}

	certificate := SigningCertificate{
		UserName:   user.UserName,
		ID:         generateLongID(),
		Body:       body,
		Status:     accessKeyActive,
		UploadDate: time.Now().UTC(),
	}
	user.SigningCertificates = append(user.SigningCertificates, certificate)

	s.saveLocked()

	return &certificate, nil
}

// ListSigningCertificates lists the certificates of a user in ID order.
func (s *MemoryStorage) ListSigningCertificates(_ context.Context, userName string, page PageRequest) ([]SigningCertificate, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	name, user, err := s.userLocked(userName)
	if err != nil {
		return nil, PageInfo{}, err
	}

	certificates := slices.Clone(user.SigningCertificates)
	for i := range certificates {
		certificates[i].UserName = user.UserName
	}

	id := func(c SigningCertificate) string { return c.ID }

	slices.SortFunc(certificates, func(a, b SigningCertificate) int { return strings.Compare(a.ID, b.ID) })

	return paginate(certificates, id, signingCertificatesScope+name, page, false)
}

// UpdateSigningCertificate sets the status of a certificate.
func (s *MemoryStorage) UpdateSigningCertificate(_ context.Context, userName, id, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, i, err := s.signingCertificateLocked(userName, id)
	if err != nil {
		return err
	}

	user.SigningCertificates[i].Status = status

	s.saveLocked()

	return nil
}

// DeleteSigningCertificate removes a certificate from a user.
func (s *MemoryStorage) DeleteSigningCertificate(_ context.Context, userName, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, i, err := s.signingCertificateLocked(userName, id)
	if err != nil {
		return err
	}

	user.SigningCertificates = slices.Delete(user.SigningCertificates, i, i+1)

	s.saveLocked()

	return nil
}

// UploadSigningCertificate handles the UploadSigningCertificate action.
func (s *Service) UploadSigningCertificate(w http.ResponseWriter, r *http.Request) {
	body := getFormValue(r, "CertificateBody")

	var bodyErr *Error

	switch {
	case body == "":
		bodyErr = missingParam("CertificateBody")
	case len(body) > maxCertificateBodyLength:
		bodyErr = validationFailure("CertificateBody", "****", "Member must have length less than or equal to 16384")
	case certificateDER(body) == nil:
		bodyErr = &Error{Code: errMalformedCertificate, Message: "The certificate is malformed."}
	}

	userName, userErr := s.requestUserName(r)
	if !checkParams(w, bodyErr, userErr) {
		return
	}

	certificate, err := s.storage.UploadSigningCertificate(r.Context(), userName, body)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UploadSigningCertificateResponse{
		UploadSigningCertificateResult: UploadSigningCertificateResult{Certificate: *certificate},
		ResponseMetadata:               newMetadata(),
	})
}

// ListSigningCertificates handles the ListSigningCertificates action.
func (s *Service) ListSigningCertificates(w http.ResponseWriter, r *http.Request) {
	userName, page, ok := s.userListParams(w, r)
	if !ok {
		return
	}

	certificates, info, err := s.storage.ListSigningCertificates(r.Context(), userName, page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListSigningCertificatesResponse{
		ListSigningCertificatesResult: ListSigningCertificatesResult{
			Certificates: Members[SigningCertificate]{Items: certificates}, IsTruncated: info.IsTruncated, Marker: info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// UpdateSigningCertificate handles the UpdateSigningCertificate action.
func (s *Service) UpdateSigningCertificate(w http.ResponseWriter, r *http.Request) {
	id, status := getFormValue(r, "CertificateId"), getFormValue(r, "Status")
	userName, userErr := s.requestUserName(r)

	if !checkParams(w, validateRequired("CertificateId", id), validateStatus(status), userErr) {
		return
	}

	if err := s.storage.UpdateSigningCertificate(r.Context(), userName, id, status); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateSigningCertificateResponse{ResponseMetadata: newMetadata()})
}

// DeleteSigningCertificate handles the DeleteSigningCertificate action.
func (s *Service) DeleteSigningCertificate(w http.ResponseWriter, r *http.Request) {
	id := getFormValue(r, "CertificateId")
	userName, userErr := s.requestUserName(r)

	if !checkParams(w, validateRequired("CertificateId", id), userErr) {
		return
	}

	if err := s.storage.DeleteSigningCertificate(r.Context(), userName, id); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteSigningCertificateResponse{ResponseMetadata: newMetadata()})
}
