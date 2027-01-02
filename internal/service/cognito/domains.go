package cognito

import (
	"context"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

const (
	domainStatusActive = "ACTIVE"
	msgNoSuchDomain    = "No such domain or user pool exists"
)

// domainPattern is the form of a domain: letters, digits and hyphens, with dots
// in the name of a custom domain.
var domainPattern = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9.-]{0,61}[a-z0-9])?$`)

// CreateUserPoolDomain handles the CreateUserPoolDomain API. kumo records the
// domain of a pool and serves no pages on it.
func (s *Service) CreateUserPoolDomain(w http.ResponseWriter, r *http.Request) {
	var req UserPoolDomainRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	pool, err := s.storage.CreateUserPoolDomain(r.Context(), &req)
	writeDomainChanged(w, pool, req.Domain, err)
}

// UpdateUserPoolDomain handles the UpdateUserPoolDomain API.
func (s *Service) UpdateUserPoolDomain(w http.ResponseWriter, r *http.Request) {
	var req UserPoolDomainRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	pool, err := s.storage.UpdateUserPoolDomain(r.Context(), &req)
	writeDomainChanged(w, pool, req.Domain, err)
}

// DescribeUserPoolDomain handles the DescribeUserPoolDomain API, which
// describes a domain that no pool has as nothing.
func (s *Service) DescribeUserPoolDomain(w http.ResponseWriter, r *http.Request) {
	var req UserPoolDomainRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	description := &DomainDescription{}

	if pool, ok := s.storage.FindUserPoolByDomain(r.Context(), req.Domain); ok {
		description = &DomainDescription{
			UserPoolID:             pool.ID,
			AWSAccountID:           service.AccountID(),
			Domain:                 req.Domain,
			CloudFrontDistribution: distributionName(req.Domain),
			Status:                 domainStatusActive,
			ManagedLoginVersion:    pool.ManagedLoginVersion,
		}
		if req.Domain == pool.CustomDomain {
			description.CustomDomainConfig = &CustomDomainConfig{CertificateArn: pool.CertificateArn}
		}
	}

	writeResponse(w, &DescribeUserPoolDomainResponse{DomainDescription: description})
}

// DeleteUserPoolDomain handles the DeleteUserPoolDomain API.
func (s *Service) DeleteUserPoolDomain(w http.ResponseWriter, r *http.Request) {
	var req UserPoolDomainRequest
	if !decodeCognitoRequest(w, r, &req) {
		return
	}

	writeEmpty(w, s.storage.DeleteUserPoolDomain(r.Context(), req.UserPoolID, req.Domain))
}

// writeDomainChanged writes the response to a request that created or changed
// the domain of a pool, or err.
func writeDomainChanged(w http.ResponseWriter, pool *UserPool, domain string, err error) {
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &UserPoolDomainResponse{ManagedLoginVersion: pool.ManagedLoginVersion}
	if domain == pool.CustomDomain {
		resp.CloudFrontDomain = distributionName(domain)
	}

	writeResponse(w, resp)
}

// distributionName is what stands for the CloudFront distribution of a domain.
// There is none, and a name under .invalid leads nowhere.
func distributionName(domain string) string {
	return strings.ReplaceAll(domain, ".", "-") + ".cloudfront.invalid"
}

// CreateUserPoolDomain gives a pool a domain that no other has: the prefix of
// one under Cognito's, or, with a certificate, a custom one.
func (s *MemoryStorage) CreateUserPoolDomain(_ context.Context, req *UserPoolDomainRequest) (*UserPool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, ok := s.UserPools[req.UserPoolID]
	if !ok {
		return nil, &ServiceError{Code: errUserPoolNotFound, Message: msgUserPoolNotFound}
	}

	if !domainPattern.MatchString(req.Domain) {
		return nil, invalidParameter("Domain must be lowercase letters, digits and hyphens, of at most 63 characters")
	}

	if _, taken := s.poolByDomainLocked(req.Domain); taken {
		return nil, invalidParameter("Domain already associated with another user pool.")
	}

	updated := *pool

	slot := &updated.Domain
	if req.CustomDomainConfig != nil {
		slot = &updated.CustomDomain
		updated.CertificateArn = req.CustomDomainConfig.CertificateArn
	}

	if *slot != "" {
		return nil, invalidParameter("User pool already has a domain configured.")
	}

	*slot = req.Domain
	updated.ManagedLoginVersion = req.ManagedLoginVersion
	updated.LastModifiedDate = time.Now()
	s.UserPools[pool.ID] = &updated

	s.saveLocked()

	return &updated, nil
}

// UpdateUserPoolDomain changes the certificate and managed login version of the
// domain of a pool.
func (s *MemoryStorage) UpdateUserPoolDomain(_ context.Context, req *UserPoolDomainRequest) (*UserPool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, ok := s.poolByDomainLocked(req.Domain)
	if !ok || pool.ID != req.UserPoolID {
		return nil, invalidParameter(msgNoSuchDomain)
	}

	updated := *pool
	if req.CustomDomainConfig != nil && req.Domain == pool.CustomDomain {
		updated.CertificateArn = req.CustomDomainConfig.CertificateArn
	}

	if req.ManagedLoginVersion != nil {
		updated.ManagedLoginVersion = req.ManagedLoginVersion
	}

	updated.LastModifiedDate = time.Now()
	s.UserPools[pool.ID] = &updated

	s.saveLocked()

	return &updated, nil
}

// DeleteUserPoolDomain takes a domain from a pool.
func (s *MemoryStorage) DeleteUserPoolDomain(_ context.Context, userPoolID, domain string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	pool, ok := s.poolByDomainLocked(domain)
	if !ok || pool.ID != userPoolID {
		return invalidParameter(msgNoSuchDomain)
	}

	updated := *pool
	if domain == pool.CustomDomain {
		updated.CustomDomain, updated.CertificateArn = "", ""
	} else {
		updated.Domain = ""
	}

	updated.LastModifiedDate = time.Now()
	s.UserPools[pool.ID] = &updated

	s.saveLocked()

	return nil
}

// FindUserPoolByDomain returns the pool that has the domain.
func (s *MemoryStorage) FindUserPoolByDomain(_ context.Context, domain string) (*UserPool, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return s.poolByDomainLocked(domain)
}

// poolByDomainLocked is FindUserPoolByDomain for a caller that holds s.mu.
func (s *MemoryStorage) poolByDomainLocked(domain string) (*UserPool, bool) {
	if domain == "" {
		return nil, false
	}

	for _, pool := range s.UserPools {
		if pool.Domain == domain || pool.CustomDomain == domain {
			return pool, true
		}
	}

	return nil, false
}
