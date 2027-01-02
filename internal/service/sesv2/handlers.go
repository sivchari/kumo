package sesv2

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/sivchari/kumo/internal/service"
)

// CreateEmailIdentity handles the CreateEmailIdentity operation.
func (s *Service) CreateEmailIdentity(w http.ResponseWriter, r *http.Request) {
	var req CreateEmailIdentityRequest
	if !readRequest(w, r, &req) {
		return
	}

	identity, err := s.storage.CreateEmailIdentity(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, CreateEmailIdentityResponse{
		IdentityType:             identity.IdentityType,
		VerifiedForSendingStatus: identity.VerifiedForSendingStatus,
		DkimAttributes:           identity.DkimAttributes,
	})
}

// GetEmailIdentity handles the GetEmailIdentity operation.
func (s *Service) GetEmailIdentity(w http.ResponseWriter, r *http.Request) {
	identity, err := s.storage.GetEmailIdentity(r.Context(), r.PathValue("emailIdentity"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetEmailIdentityResponse{
		IdentityType:             identity.IdentityType,
		FeedbackForwardingStatus: !identity.FeedbackForwardingDisabled,
		VerifiedForSendingStatus: identity.VerifiedForSendingStatus,
		VerificationStatus:       statusSuccess,
		DkimAttributes:           identity.DkimAttributes,
		MailFromAttributes:       mailFromAttributes(identity),
		ConfigurationSetName:     identity.ConfigurationSetName,
		Tags:                     identity.Tags,
	})
}

// ListEmailIdentities handles the ListEmailIdentities operation.
func (s *Service) ListEmailIdentities(w http.ResponseWriter, r *http.Request) {
	nextToken := r.URL.Query().Get("NextToken")
	pageSize := parsePageSize(r.URL.Query().Get("PageSize"))

	identities, nextTokenOut, err := s.storage.ListEmailIdentities(r.Context(), nextToken, pageSize)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	summaries := make([]EmailIdentitySummary, 0, len(identities))
	for _, identity := range identities {
		summaries = append(summaries, EmailIdentitySummary{
			IdentityName:   identity.IdentityName,
			IdentityType:   identity.IdentityType,
			SendingEnabled: identity.VerifiedForSendingStatus,
		})
	}

	writeJSONResponse(w, ListEmailIdentitiesResponse{
		EmailIdentities: summaries,
		NextToken:       nextTokenOut,
	})
}

// DeleteEmailIdentity handles the DeleteEmailIdentity operation.
func (s *Service) DeleteEmailIdentity(w http.ResponseWriter, r *http.Request) {
	writeEmpty(w, s.storage.DeleteEmailIdentity(r.Context(), r.PathValue("emailIdentity")))
}

// CreateConfigurationSet handles the CreateConfigurationSet operation.
func (s *Service) CreateConfigurationSet(w http.ResponseWriter, r *http.Request) {
	var req CreateConfigurationSetRequest
	if !readRequest(w, r, &req) {
		return
	}

	_, err := s.storage.CreateConfigurationSet(r.Context(), &req)
	writeEmpty(w, err)
}

// GetConfigurationSet handles the GetConfigurationSet operation.
func (s *Service) GetConfigurationSet(w http.ResponseWriter, r *http.Request) {
	set, err := s.storage.GetConfigurationSet(r.Context(), r.PathValue("configurationSetName"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	response := GetConfigurationSetResponse{
		ConfigurationSetName: set.Name,
		DeliveryOptions:      set.DeliveryOptions,
		SendingOptions:       set.SendingOptions,
		TrackingOptions:      set.TrackingOptions,
		SuppressionOptions:   set.SuppressionOptions,
		VdmOptions:           set.VdmOptions,
		ArchivingOptions:     set.ArchivingOptions,
		Tags:                 set.Tags,
	}

	if options := set.ReputationOptions; options != nil {
		response.ReputationOptions = &reputationOptionsResponse{ReputationMetricsEnabled: options.ReputationMetricsEnabled}

		if options.LastFreshStart != nil {
			started := epochSeconds(options.LastFreshStart.Time)
			response.ReputationOptions.LastFreshStart = &started
		}
	}

	writeJSONResponse(w, response)
}

// ListConfigurationSets handles the ListConfigurationSets operation.
func (s *Service) ListConfigurationSets(w http.ResponseWriter, r *http.Request) {
	nextToken := r.URL.Query().Get("NextToken")
	pageSize := parsePageSize(r.URL.Query().Get("PageSize"))

	names, nextTokenOut, err := s.storage.ListConfigurationSets(r.Context(), nextToken, pageSize)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, ListConfigurationSetsResponse{
		ConfigurationSets: names,
		NextToken:         nextTokenOut,
	})
}

// DeleteConfigurationSet handles the DeleteConfigurationSet operation.
func (s *Service) DeleteConfigurationSet(w http.ResponseWriter, r *http.Request) {
	writeEmpty(w, s.storage.DeleteConfigurationSet(r.Context(), r.PathValue("configurationSetName")))
}

// CreateEmailTemplate handles the CreateEmailTemplate operation.
func (s *Service) CreateEmailTemplate(w http.ResponseWriter, r *http.Request) {
	var req CreateEmailTemplateRequest
	if !readRequest(w, r, &req) {
		return
	}

	_, err := s.storage.CreateEmailTemplate(r.Context(), &req)
	writeEmpty(w, err)
}

// GetEmailTemplate handles the GetEmailTemplate operation.
func (s *Service) GetEmailTemplate(w http.ResponseWriter, r *http.Request) {
	tmpl, err := s.storage.GetEmailTemplate(r.Context(), r.PathValue("templateName"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetEmailTemplateResponse{
		TemplateName:    tmpl.Name,
		TemplateContent: tmpl.TemplateContent,
	})
}

// UpdateEmailTemplate handles the UpdateEmailTemplate operation.
func (s *Service) UpdateEmailTemplate(w http.ResponseWriter, r *http.Request) {
	var req UpdateEmailTemplateRequest
	if !readRequest(w, r, &req) {
		return
	}

	_, err := s.storage.UpdateEmailTemplate(r.Context(), r.PathValue("templateName"), &req)
	writeEmpty(w, err)
}

// DeleteEmailTemplate handles the DeleteEmailTemplate operation.
func (s *Service) DeleteEmailTemplate(w http.ResponseWriter, r *http.Request) {
	writeEmpty(w, s.storage.DeleteEmailTemplate(r.Context(), r.PathValue("templateName")))
}

// ListEmailTemplates handles the ListEmailTemplates operation.
func (s *Service) ListEmailTemplates(w http.ResponseWriter, r *http.Request) {
	nextToken := r.URL.Query().Get("NextToken")
	pageSize := parsePageSize(r.URL.Query().Get("PageSize"))

	templates, nextTokenOut, err := s.storage.ListEmailTemplates(r.Context(), nextToken, pageSize)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	metadata := make([]EmailTemplateMetadata, 0, len(templates))
	for _, tmpl := range templates {
		metadata = append(metadata, EmailTemplateMetadata{
			TemplateName:     tmpl.Name,
			CreatedTimestamp: epochSeconds(tmpl.CreatedTimestamp),
		})
	}

	writeJSONResponse(w, ListEmailTemplatesResponse{
		TemplatesMetadata: metadata,
		NextToken:         nextTokenOut,
	})
}

// SendBulkEmail handles the SendBulkEmail operation.
func (s *Service) SendBulkEmail(w http.ResponseWriter, r *http.Request) {
	var req SendBulkEmailRequest
	if !readRequest(w, r, &req) {
		return
	}

	resp, err := s.storage.SendBulkEmail(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, resp)
}

// SendEmail handles the SendEmail operation.
func (s *Service) SendEmail(w http.ResponseWriter, r *http.Request) {
	var req SendEmailRequest
	if !readRequest(w, r, &req) {
		return
	}

	messageID, err := s.storage.SendEmail(r.Context(), &req)
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, SendEmailResponse{
		MessageID: messageID,
	})
}

// GetSentEmails handles the GetSentEmails operation.
func (s *Service) GetSentEmails(w http.ResponseWriter, r *http.Request) {
	emails, err := s.storage.GetSentEmails(r.Context())
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, GetSentEmailsResponse{
		SentEmails: emails,
	})
}

// Helper functions.

// readRequest decodes the body of r into req, answering r if it cannot.
func readRequest(w http.ResponseWriter, r *http.Request, req any) bool {
	if err := service.ReadJSONRequest(r, req); err != nil {
		writeError(w, errBadRequest, "Invalid request body", http.StatusBadRequest)

		return false
	}

	return true
}

// writeEmpty answers an operation that returns nothing but whether it failed.
func writeEmpty(w http.ResponseWriter, err error) {
	if err != nil {
		writeStorageError(w, err)

		return
	}

	w.WriteHeader(http.StatusOK)
}

// writeStorageError answers an error of the storage. AWS answers what does not
// exist with status 404 and every other refusal with 400.
func writeStorageError(w http.ResponseWriter, err error) {
	var sErr *IdentityError
	if !errors.As(err, &sErr) {
		writeError(w, "InternalServiceError", "Internal server error", http.StatusInternalServerError)

		return
	}

	status := http.StatusBadRequest
	if sErr.Code == errNotFound {
		status = http.StatusNotFound
	}

	writeError(w, sErr.Code, sErr.Message, status)
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeJSON, v)
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeJSON, code, message, status)
}

// parsePageSize parses the page size from a string, returning 100 as default.
func parsePageSize(s string) int32 {
	const maxPageSize = 1000

	if s == "" {
		return defaultPageSize
	}

	n, err := strconv.ParseInt(s, 10, 32)
	if err != nil || n <= 0 || n > maxPageSize {
		return defaultPageSize
	}

	return int32(n)
}
