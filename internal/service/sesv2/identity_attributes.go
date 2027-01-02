package sesv2

import (
	"context"
	"net/http"
	"strings"

	"github.com/sivchari/kumo/internal/mailparse"
)

// What SES does with a message when the MX record of the MAIL FROM domain is
// missing, unless an identity says otherwise.
const defaultBehaviorOnMxFailure = "USE_DEFAULT_VALUE"

// UpdateEmailIdentity applies change to the identity name. The identity stays
// as it was if change returns an error.
func (s *MemoryStorage) UpdateEmailIdentity(_ context.Context, name string, change func(*EmailIdentity) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	identity, exists := s.EmailIdentities[name]
	if !exists {
		return &IdentityError{Code: errNotFound, Message: msgIdentityNotExist}
	}

	changed := identity.clone()
	if err := change(changed); err != nil {
		return err
	}

	s.EmailIdentities[name] = changed

	s.saveLocked()

	return nil
}

// senderIdentity returns the identity that covers the sender from, that of the
// address before that of its domain, or nil. s.mu must be held.
func (s *MemoryStorage) senderIdentity(from string) *EmailIdentity {
	address := mailparse.Address(from)
	if identity, exists := s.EmailIdentities[address]; exists {
		return identity
	}

	_, domain, _ := strings.Cut(address, "@")

	return s.EmailIdentities[domain]
}

// configurationSetFor returns the configuration set of a message from from
// that names the set named: that one, else the default of the sender's identity
// if it still exists. s.mu must be held.
func (s *MemoryStorage) configurationSetFor(named, from string) string {
	if named != "" {
		return named
	}

	identity := s.senderIdentity(from)
	if identity == nil {
		return ""
	}

	if _, exists := s.ConfigurationSets[identity.ConfigurationSetName]; !exists {
		return ""
	}

	return identity.ConfigurationSetName
}

// mailFromAttributes returns the MAIL FROM settings of an identity as a
// response gives them.
func mailFromAttributes(identity *EmailIdentity) *MailFromAttributes {
	attributes := &MailFromAttributes{
		MailFromDomain:      identity.MailFromDomain,
		BehaviorOnMxFailure: identity.BehaviorOnMxFailure,
	}

	if attributes.BehaviorOnMxFailure == "" {
		attributes.BehaviorOnMxFailure = defaultBehaviorOnMxFailure
	}

	if attributes.MailFromDomain != "" {
		attributes.MailFromDomainStatus = statusSuccess
	}

	return attributes
}

// PutEmailIdentityMailFromAttributes handles the
// PutEmailIdentityMailFromAttributes operation.
func (s *Service) PutEmailIdentityMailFromAttributes(w http.ResponseWriter, r *http.Request) {
	var req PutMailFromAttributesRequest

	s.putEmailIdentityAttributes(w, r, &req, func(identity *EmailIdentity) {
		identity.MailFromDomain, identity.BehaviorOnMxFailure = req.MailFromDomain, req.BehaviorOnMxFailure
	})
}

// PutEmailIdentityFeedbackAttributes handles the
// PutEmailIdentityFeedbackAttributes operation.
func (s *Service) PutEmailIdentityFeedbackAttributes(w http.ResponseWriter, r *http.Request) {
	var req PutFeedbackAttributesRequest

	s.putEmailIdentityAttributes(w, r, &req, func(identity *EmailIdentity) {
		identity.FeedbackForwardingDisabled = !req.EmailForwardingEnabled
	})
}

// PutEmailIdentityDkimAttributes handles the PutEmailIdentityDkimAttributes
// operation.
func (s *Service) PutEmailIdentityDkimAttributes(w http.ResponseWriter, r *http.Request) {
	var req PutDkimAttributesRequest

	s.putEmailIdentityAttributes(w, r, &req, func(identity *EmailIdentity) {
		if identity.DkimAttributes == nil {
			identity.DkimAttributes = dkimFor(identity.IdentityName, nil)
		}

		identity.DkimAttributes.SigningEnabled = req.SigningEnabled
	})
}

// PutEmailIdentityConfigurationSetAttributes handles the
// PutEmailIdentityConfigurationSetAttributes operation.
func (s *Service) PutEmailIdentityConfigurationSetAttributes(w http.ResponseWriter, r *http.Request) {
	var req PutIdentityConfigurationSetRequest
	if !readRequest(w, r, &req) {
		return
	}

	if name := req.ConfigurationSetName; name != "" {
		if _, err := s.storage.GetConfigurationSet(r.Context(), name); err != nil {
			writeStorageError(w, err)

			return
		}
	}

	writeEmpty(w, s.storage.UpdateEmailIdentity(r.Context(), r.PathValue("emailIdentity"), func(identity *EmailIdentity) error {
		identity.ConfigurationSetName = req.ConfigurationSetName

		return nil
	}))
}

// PutEmailIdentityDkimSigningAttributes handles the
// PutEmailIdentityDkimSigningAttributes operation.
func (s *Service) PutEmailIdentityDkimSigningAttributes(w http.ResponseWriter, r *http.Request) {
	var req PutDkimSigningAttributesRequest
	if !readRequest(w, r, &req) {
		return
	}

	attrs := req.SigningAttributes

	switch {
	case req.SigningAttributesOrigin != dkimOriginExternal:
		attrs = nil
	case attrs == nil || attrs.DomainSigningSelector == "" || attrs.DomainSigningPrivateKey == "":
		writeError(w, errBadRequest, "An external key needs a selector and a private key", http.StatusBadRequest)

		return
	}

	var dkim *DkimAttributes

	err := s.storage.UpdateEmailIdentity(r.Context(), r.PathValue("emailIdentity"), func(identity *EmailIdentity) error {
		dkim = dkimFor(identity.IdentityName, attrs)
		if identity.DkimAttributes != nil {
			dkim.SigningEnabled = identity.DkimAttributes.SigningEnabled
		}

		identity.DkimAttributes = dkim

		return nil
	})
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, PutDkimSigningAttributesResponse{DkimStatus: dkim.Status, DkimTokens: dkim.Tokens})
}

// putEmailIdentityAttributes reads the request into req and then lets change
// set it on the identity that the path names.
func (s *Service) putEmailIdentityAttributes(w http.ResponseWriter, r *http.Request, req any, change func(*EmailIdentity)) {
	if !readRequest(w, r, req) {
		return
	}

	writeEmpty(w, s.storage.UpdateEmailIdentity(r.Context(), r.PathValue("emailIdentity"), func(identity *EmailIdentity) error {
		change(identity)

		return nil
	}))
}
