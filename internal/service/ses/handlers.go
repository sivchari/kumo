package ses

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/mailparse"
	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/sesv2"
)

const sesXMLNS = "http://ses.amazonaws.com/doc/2010-12-01/"

// Error codes for SES.
const (
	errInvalidParameter     = "InvalidParameterValue"
	errInternalServiceError = "InternalError"
	errInvalidAction        = "InvalidAction"
)

// VerifyEmailIdentity handles the VerifyEmailIdentity action.
func (s *Service) VerifyEmailIdentity(w http.ResponseWriter, r *http.Request) {
	var req VerifyEmailIdentityRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.EmailAddress == "" {
		writeError(w, errInvalidParameter, "EmailAddress is required", http.StatusBadRequest)

		return
	}

	if err := s.storage.VerifyEmailIdentity(r.Context(), req.EmailAddress); err != nil {
		writeError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)

		return
	}

	writeXMLResponse(w, XMLVerifyEmailIdentityResponse{
		Xmlns: sesXMLNS,
		ResponseMetadata: ResponseMetadata{
			RequestID: uuid.New().String(),
		},
	})
}

// SendEmail handles the SendEmail action.
func (s *Service) SendEmail(w http.ResponseWriter, r *http.Request) {
	var req SendEmailRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	destinations := make([]string, 0, len(req.DestinationToAddresses)+len(req.DestinationCcAddresses)+len(req.DestinationBccAddresses))
	destinations = append(destinations, req.DestinationToAddresses...)
	destinations = append(destinations, req.DestinationCcAddresses...)
	destinations = append(destinations, req.DestinationBccAddresses...)

	if len(destinations) == 0 {
		writeError(w, errInvalidParameter, "Destination is required", http.StatusBadRequest)

		return
	}

	email := &SentEmail{
		Source:               req.Source,
		Subject:              req.MessageSubjectData,
		Body:                 req.MessageBodyTextData,
		HTMLBody:             req.MessageBodyHTMLData,
		Destination:          destinations,
		ReplyToAddresses:     req.ReplyToAddresses,
		Tags:                 req.Tags,
		ConfigurationSetName: req.ConfigurationSetName,
		Recipients: &sesv2.Destination{
			ToAddresses:  req.DestinationToAddresses,
			CcAddresses:  req.DestinationCcAddresses,
			BccAddresses: req.DestinationBccAddresses,
		},
	}

	messageID, err := s.storage.SendEmail(r.Context(), email)
	if err != nil {
		writeSendError(w, err)

		return
	}

	writeXMLResponse(w, XMLSendEmailResponse{
		Xmlns: sesXMLNS,
		SendEmailResult: XMLSendEmailResult{
			MessageID: messageID,
		},
		ResponseMetadata: ResponseMetadata{
			RequestID: uuid.New().String(),
		},
	})
}

// SendRawEmail handles the SendRawEmail action.
func (s *Service) SendRawEmail(w http.ResponseWriter, r *http.Request) {
	var req SendRawEmailRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	rawBytes, err := base64.StdEncoding.DecodeString(req.RawMessageData)
	if err != nil {
		rawBytes = []byte(req.RawMessageData)
	}

	message := mailparse.Parse(rawBytes)

	var recipients *sesv2.Destination

	destinations := req.Destinations
	if len(destinations) == 0 {
		destinations = slices.Concat(message.To, message.Cc, message.Bcc)
		recipients = &sesv2.Destination{ToAddresses: message.To, CcAddresses: message.Cc, BccAddresses: message.Bcc}
	}

	source := req.Source
	if source == "" {
		source = message.From
	}

	email := &SentEmail{
		Source:               source,
		Subject:              message.Subject,
		Body:                 message.Text,
		HTMLBody:             message.HTML,
		RawData:              string(rawBytes),
		Destination:          destinations,
		Tags:                 req.Tags,
		ConfigurationSetName: cmp.Or(req.ConfigurationSetName, message.ConfigurationSet),
		Recipients:           recipients,
	}

	messageID, err := s.storage.SendEmail(r.Context(), email)
	if err != nil {
		writeSendError(w, err)

		return
	}

	writeXMLResponse(w, XMLSendRawEmailResponse{
		Xmlns: sesXMLNS,
		SendRawEmailResult: XMLSendRawEmailResult{
			MessageID: messageID,
		},
		ResponseMetadata: ResponseMetadata{
			RequestID: uuid.New().String(),
		},
	})
}

// ListIdentities handles the ListIdentities action.
func (s *Service) ListIdentities(w http.ResponseWriter, r *http.Request) {
	identities, err := s.storage.ListIdentities(r.Context())
	if err != nil {
		writeError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)

		return
	}

	writeXMLResponse(w, XMLListIdentitiesResponse{
		Xmlns: sesXMLNS,
		ListIdentitiesResult: XMLListIdentitiesResult{
			Identities: XMLIdentities{
				Member: identities,
			},
		},
		ResponseMetadata: ResponseMetadata{
			RequestID: uuid.New().String(),
		},
	})
}

// DeleteIdentity handles the DeleteIdentity action.
func (s *Service) DeleteIdentity(w http.ResponseWriter, r *http.Request) {
	var req DeleteIdentityRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if err := s.storage.DeleteIdentity(r.Context(), req.Identity); err != nil {
		writeError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)

		return
	}

	writeXMLResponse(w, XMLDeleteIdentityResponse{
		Xmlns: sesXMLNS,
		ResponseMetadata: ResponseMetadata{
			RequestID: uuid.New().String(),
		},
	})
}

// GetIdentityVerificationAttributes handles the GetIdentityVerificationAttributes action.
func (s *Service) GetIdentityVerificationAttributes(w http.ResponseWriter, r *http.Request) {
	var req GetIdentityVerificationAttributesRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeError(w, errInvalidParameter, "Failed to parse request body", http.StatusBadRequest)

		return
	}

	attrs, err := s.storage.GetIdentityVerificationAttributes(r.Context(), req.Identities)
	if err != nil {
		writeError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)

		return
	}

	entries := make([]XMLVerificationEntry, 0, len(attrs))
	for identity, status := range attrs {
		entries = append(entries, XMLVerificationEntry{
			Key: identity,
			Value: XMLVerificationAttributeValue{
				VerificationStatus: status,
			},
		})
	}

	writeXMLResponse(w, XMLGetIdentityVerificationAttributesResponse{
		Xmlns: sesXMLNS,
		GetIdentityVerificationAttributesResult: XMLGetIdentityVerificationAttributesResult{
			VerificationAttributes: XMLVerificationAttributes{
				Entry: entries,
			},
		},
		ResponseMetadata: ResponseMetadata{
			RequestID: uuid.New().String(),
		},
	})
}

// GetMailbox handles the kumo-specific mailbox endpoint.
// This returns all sent emails for a given sender, exposed at /_aws/ses?email=...
func (s *Service) GetMailbox(w http.ResponseWriter, r *http.Request) {
	email := r.URL.Query().Get("email")
	if email == "" {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": "email query parameter is required",
		})

		return
	}

	emails, err := s.storage.GetMailbox(r.Context(), email)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusInternalServerError)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"error": "failed to get mailbox",
		})

		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(emails)
}

// actionHandlers returns a map of action names to handler functions.
func (s *Service) actionHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	handlers := map[string]func(http.ResponseWriter, *http.Request){
		"VerifyEmailIdentity":               s.VerifyEmailIdentity,
		"SendEmail":                         s.SendEmail,
		"SendRawEmail":                      s.SendRawEmail,
		"ListIdentities":                    s.ListIdentities,
		"DeleteIdentity":                    s.DeleteIdentity,
		"GetIdentityVerificationAttributes": s.GetIdentityVerificationAttributes,
	}
	maps.Copy(handlers, s.configurationSetHandlers())

	return handlers
}

func (s *Service) configurationSetHandlers() map[string]func(http.ResponseWriter, *http.Request) {
	return map[string]func(http.ResponseWriter, *http.Request){
		"CreateConfigurationSet":                         s.CreateConfigurationSet,
		"DeleteConfigurationSet":                         s.DeleteConfigurationSet,
		"ListConfigurationSets":                          s.ListConfigurationSets,
		"DescribeConfigurationSet":                       s.DescribeConfigurationSet,
		"PutConfigurationSetDeliveryOptions":             s.PutConfigurationSetDeliveryOptions,
		"UpdateConfigurationSetSendingEnabled":           s.UpdateConfigurationSetSendingEnabled,
		"UpdateConfigurationSetReputationMetricsEnabled": s.UpdateConfigurationSetReputationMetricsEnabled,
		"CreateConfigurationSetTrackingOptions":          s.CreateConfigurationSetTrackingOptions,
		"UpdateConfigurationSetTrackingOptions":          s.UpdateConfigurationSetTrackingOptions,
		"DeleteConfigurationSetTrackingOptions":          s.DeleteConfigurationSetTrackingOptions,
		"CreateConfigurationSetEventDestination":         s.CreateConfigurationSetEventDestination,
		"UpdateConfigurationSetEventDestination":         s.UpdateConfigurationSetEventDestination,
		"DeleteConfigurationSetEventDestination":         s.DeleteConfigurationSetEventDestination,
	}
}

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, s.TargetPrefix()+".")

	handlers := s.actionHandlers()
	if handler, ok := handlers[action]; ok {
		handler(w, r)

		return
	}

	writeError(w, errInvalidAction, "The action "+action+" is not valid", http.StatusBadRequest)
}

// Helper functions.

// writeXMLResponse writes an XML response with HTTP 200 OK.
func writeXMLResponse(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", uuid.New().String())
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(v)
}

// writeSendError answers a message that was not recorded with the codes of SES
// v1.
func writeSendError(w http.ResponseWriter, err error) {
	var refused *Error
	if errors.As(err, &refused) {
		switch refused.Code {
		case sesv2.CodeNotFound:
			writeError(w, "ConfigurationSetDoesNotExist", refused.Message, http.StatusBadRequest)

			return
		case sesv2.CodeSendingPaused:
			writeError(w, "ConfigurationSetSendingPausedException", refused.Message, http.StatusBadRequest)

			return
		}
	}

	writeError(w, errInternalServiceError, "Internal server error", http.StatusInternalServerError)
}

// writeError writes an SES error response in XML format.
func writeError(w http.ResponseWriter, code, message string, status int) {
	requestID := uuid.New().String()

	w.Header().Set("Content-Type", "text/xml; charset=utf-8")
	w.Header().Set("x-amzn-RequestId", requestID)
	w.WriteHeader(status)
	_, _ = w.Write([]byte(xml.Header))
	_ = xml.NewEncoder(w).Encode(XMLErrorResponse{
		Xmlns: sesXMLNS,
		Error: XMLErrorDetail{
			Type:    "Sender",
			Code:    code,
			Message: message,
		},
		RequestID: requestID,
	})
}
