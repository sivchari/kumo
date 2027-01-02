package iam

import (
	"context"
	"crypto/rand"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	maxServiceCredentialsPerService = 2
	serviceCredentialsScope         = "service-credentials:"

	errNotSupportedService = "NotSupportedService"
)

// serviceCredentialServices are the services that issue a user name and
// password. Those that issue API keys instead are not implemented.
var serviceCredentialServices = []string{"codecommit.amazonaws.com", "cassandra.amazonaws.com"}

// ServiceSpecificCredential is a user name and password a user signs in to one
// service with.
type ServiceSpecificCredential struct {
	CreateDate      time.Time `xml:"CreateDate"`
	ServiceName     string    `xml:"ServiceName"`
	ServiceUserName string    `xml:"ServiceUserName"`
	// ServicePassword is set only when the credential is created or reset; it
	// is not stored.
	ServicePassword string `json:"-" xml:"ServicePassword,omitempty"`
	ID              string `xml:"ServiceSpecificCredentialId"`
	UserName        string `xml:"UserName"`
	Status          string `xml:"Status"`
}

// ServiceSpecificCredentialResult holds one credential.
type ServiceSpecificCredentialResult struct {
	ServiceSpecificCredential ServiceSpecificCredential `xml:"ServiceSpecificCredential"`
}

// CreateServiceSpecificCredentialResponse represents a
// CreateServiceSpecificCredential response.
type CreateServiceSpecificCredentialResponse struct {
	CreateServiceSpecificCredentialResult ServiceSpecificCredentialResult `xml:"CreateServiceSpecificCredentialResult"`
	ResponseMetadata                      ResponseMetadata                `xml:"ResponseMetadata"`
}

// ResetServiceSpecificCredentialResponse represents a
// ResetServiceSpecificCredential response.
type ResetServiceSpecificCredentialResponse struct {
	ResetServiceSpecificCredentialResult ServiceSpecificCredentialResult `xml:"ResetServiceSpecificCredentialResult"`
	ResponseMetadata                     ResponseMetadata                `xml:"ResponseMetadata"`
}

// ListServiceSpecificCredentialsResult is one page of credentials.
type ListServiceSpecificCredentialsResult struct {
	ServiceSpecificCredentials Members[ServiceSpecificCredential] `xml:"ServiceSpecificCredentials"`
	IsTruncated                bool                               `xml:"IsTruncated"`
	Marker                     string                             `xml:"Marker,omitempty"`
}

// ListServiceSpecificCredentialsResponse represents a
// ListServiceSpecificCredentials response.
type ListServiceSpecificCredentialsResponse struct {
	ListServiceSpecificCredentialsResult ListServiceSpecificCredentialsResult `xml:"ListServiceSpecificCredentialsResult"`
	ResponseMetadata                     ResponseMetadata                     `xml:"ResponseMetadata"`
}

// UpdateServiceSpecificCredentialResponse represents an
// UpdateServiceSpecificCredential response.
type UpdateServiceSpecificCredentialResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteServiceSpecificCredentialResponse represents a
// DeleteServiceSpecificCredential response.
type DeleteServiceSpecificCredentialResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// serviceCredentialLocked returns the user and the position of its credential;
// the caller must hold s.mu.
func (s *MemoryStorage) serviceCredentialLocked(userName, id string) (*User, int, error) {
	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, 0, err
	}

	i := slices.IndexFunc(user.ServiceCredentials, func(c ServiceSpecificCredential) bool { return c.ID == id })
	if i < 0 {
		return nil, 0, &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("Service specific credential %s cannot be found.", id)}
	}

	return user, i, nil
}

// serviceUserName picks the first sign-in name of the user that no credential
// for the service holds: the user name, then the user name with a number.
func (s *MemoryStorage) serviceUserName(user *User, serviceName string) string {
	name := fmt.Sprintf("%s-at-%s", user.UserName, s.accountID)

	for i := 1; slices.ContainsFunc(user.ServiceCredentials, func(c ServiceSpecificCredential) bool {
		return c.ServiceName == serviceName && c.ServiceUserName == name
	}); i++ {
		name = fmt.Sprintf("%s+%d-at-%s", user.UserName, i, s.accountID)
	}

	return name
}

// CreateServiceSpecificCredential issues a credential for one service.
func (s *MemoryStorage) CreateServiceSpecificCredential(_ context.Context, userName, serviceName string) (*ServiceSpecificCredential, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, user, err := s.userLocked(userName)
	if err != nil {
		return nil, err
	}

	held := 0

	for _, c := range user.ServiceCredentials {
		if c.ServiceName == serviceName {
			held++
		}
	}

	if held >= maxServiceCredentialsPerService {
		return nil, &Error{
			Code:    errLimitExceeded,
			Message: fmt.Sprintf("Cannot exceed quota for ServiceSpecificCredentialsPerUser: %d", maxServiceCredentialsPerService),
		}
	}

	credential := ServiceSpecificCredential{
		CreateDate:      time.Now().UTC(),
		ServiceName:     serviceName,
		ServiceUserName: s.serviceUserName(user, serviceName),
		ID:              generateID("ACCA"),
		UserName:        user.UserName,
		Status:          accessKeyActive,
	}
	user.ServiceCredentials = append(user.ServiceCredentials, credential)

	s.saveLocked()

	credential.ServicePassword = rand.Text()

	return &credential, nil
}

// ResetServiceSpecificCredential gives a credential a new password.
func (s *MemoryStorage) ResetServiceSpecificCredential(_ context.Context, userName, id string) (*ServiceSpecificCredential, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, i, err := s.serviceCredentialLocked(userName, id)
	if err != nil {
		return nil, err
	}

	credential := user.ServiceCredentials[i]
	credential.UserName = user.UserName
	credential.ServicePassword = rand.Text()

	return &credential, nil
}

// ListServiceSpecificCredentials lists, in ID order, the credentials of a user,
// or of every user when userName is empty, for one service or for all when
// serviceName is empty.
func (s *MemoryStorage) ListServiceSpecificCredentials(_ context.Context, userName, serviceName string, page PageRequest) ([]ServiceSpecificCredential, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var users []*User

	scope := serviceCredentialsScope + serviceName + " "

	if userName == "" {
		for _, user := range s.Users {
			users = append(users, user)
		}
	} else {
		name, user, err := s.userLocked(userName)
		if err != nil {
			return nil, PageInfo{}, err
		}

		users, scope = []*User{user}, scope+name
	}

	var credentials []ServiceSpecificCredential

	for _, user := range users {
		for _, c := range user.ServiceCredentials {
			if serviceName == "" || c.ServiceName == serviceName {
				c.UserName = user.UserName
				credentials = append(credentials, c)
			}
		}
	}

	id := func(c ServiceSpecificCredential) string { return c.ID }

	slices.SortFunc(credentials, func(a, b ServiceSpecificCredential) int { return strings.Compare(a.ID, b.ID) })

	return paginate(credentials, id, scope, page, false)
}

// UpdateServiceSpecificCredential sets the status of a credential.
func (s *MemoryStorage) UpdateServiceSpecificCredential(_ context.Context, userName, id, status string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, i, err := s.serviceCredentialLocked(userName, id)
	if err != nil {
		return err
	}

	user.ServiceCredentials[i].Status = status

	s.saveLocked()

	return nil
}

// DeleteServiceSpecificCredential removes a credential from a user.
func (s *MemoryStorage) DeleteServiceSpecificCredential(_ context.Context, userName, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, i, err := s.serviceCredentialLocked(userName, id)
	if err != nil {
		return err
	}

	user.ServiceCredentials = slices.Delete(user.ServiceCredentials, i, i+1)

	s.saveLocked()

	return nil
}

// validateServiceName checks that a service issues these credentials.
func validateServiceName(serviceName string) *Error {
	switch {
	case serviceName == "":
		return missingParam("ServiceName")
	case !slices.Contains(serviceCredentialServices, serviceName):
		return &Error{Code: errNotSupportedService, Message: fmt.Sprintf("Service %s does not support service-specific credentials.", serviceName)}
	}

	return nil
}

// CreateServiceSpecificCredential handles the CreateServiceSpecificCredential
// action.
func (s *Service) CreateServiceSpecificCredential(w http.ResponseWriter, r *http.Request) {
	userName, serviceName := getFormValue(r, "UserName"), getFormValue(r, "ServiceName")
	if !checkParams(w, validateName("UserName", userName), validateServiceName(serviceName)) {
		return
	}

	credential, err := s.storage.CreateServiceSpecificCredential(r.Context(), userName, serviceName)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateServiceSpecificCredentialResponse{
		CreateServiceSpecificCredentialResult: ServiceSpecificCredentialResult{ServiceSpecificCredential: *credential},
		ResponseMetadata:                      newMetadata(),
	})
}

// ResetServiceSpecificCredential handles the ResetServiceSpecificCredential
// action.
func (s *Service) ResetServiceSpecificCredential(w http.ResponseWriter, r *http.Request) {
	id := getFormValue(r, "ServiceSpecificCredentialId")
	userName, userErr := s.requestUserName(r)

	if !checkParams(w, validateRequired("ServiceSpecificCredentialId", id), userErr) {
		return
	}

	credential, err := s.storage.ResetServiceSpecificCredential(r.Context(), userName, id)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ResetServiceSpecificCredentialResponse{
		ResetServiceSpecificCredentialResult: ServiceSpecificCredentialResult{ServiceSpecificCredential: *credential},
		ResponseMetadata:                     newMetadata(),
	})
}

// ListServiceSpecificCredentials handles the ListServiceSpecificCredentials
// action.
func (s *Service) ListServiceSpecificCredentials(w http.ResponseWriter, r *http.Request) {
	var (
		userName string
		page     PageRequest
		ok       bool
	)

	if getFormValue(r, "AllUsers") == formTrue {
		var pageErr *Error

		page, pageErr = pageRequestFrom(r)
		ok = checkParams(w, pageErr)
	} else {
		userName, page, ok = s.userListParams(w, r)
	}

	if !ok {
		return
	}

	credentials, info, err := s.storage.ListServiceSpecificCredentials(r.Context(), userName, getFormValue(r, "ServiceName"), page)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListServiceSpecificCredentialsResponse{
		ListServiceSpecificCredentialsResult: ListServiceSpecificCredentialsResult{
			ServiceSpecificCredentials: Members[ServiceSpecificCredential]{Items: credentials},
			IsTruncated:                info.IsTruncated, Marker: info.Marker,
		},
		ResponseMetadata: newMetadata(),
	})
}

// UpdateServiceSpecificCredential handles the UpdateServiceSpecificCredential
// action.
func (s *Service) UpdateServiceSpecificCredential(w http.ResponseWriter, r *http.Request) {
	id, status := getFormValue(r, "ServiceSpecificCredentialId"), getFormValue(r, "Status")
	userName, userErr := s.requestUserName(r)

	if !checkParams(w, validateRequired("ServiceSpecificCredentialId", id), validateStatus(status), userErr) {
		return
	}

	if err := s.storage.UpdateServiceSpecificCredential(r.Context(), userName, id, status); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateServiceSpecificCredentialResponse{ResponseMetadata: newMetadata()})
}

// DeleteServiceSpecificCredential handles the DeleteServiceSpecificCredential
// action.
func (s *Service) DeleteServiceSpecificCredential(w http.ResponseWriter, r *http.Request) {
	id := getFormValue(r, "ServiceSpecificCredentialId")
	userName, userErr := s.requestUserName(r)

	if !checkParams(w, validateRequired("ServiceSpecificCredentialId", id), userErr) {
		return
	}

	if err := s.storage.DeleteServiceSpecificCredential(r.Context(), userName, id); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteServiceSpecificCredentialResponse{ResponseMetadata: newMetadata()})
}
