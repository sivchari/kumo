package ses

import (
	"cmp"
	"errors"
	"net/http"
	"time"

	"github.com/sivchari/kumo/internal/service/sesv2"
)

const (
	errTemplateMissing = "TemplateDoesNotExist"
	errTemplateExists  = "AlreadyExists"
)

// The number of templates that ListTemplates returns unless asked, and the most
// it returns.
const (
	defaultTemplates = 10
	maxTemplates     = 100
)

const paramTemplateName = "TemplateName"

func templateCodes() errorCodes {
	return errorCodes{notFound: errTemplateMissing, alreadyExists: errTemplateExists}
}

// templateFields returns the name and the parts of the template of a request.
func templateFields(p params) (string, *sesv2.EmailTemplateContent) {
	const prefix = "Template."

	return p.text(prefix + paramTemplateName), &sesv2.EmailTemplateContent{
		Subject: p.text(prefix + "SubjectPart"),
		Text:    p.text(prefix + "TextPart"),
		HTML:    p.text(prefix + "HtmlPart"),
	}
}

// CreateTemplate handles the CreateTemplate action.
func (s *Service) CreateTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	name, content := templateFields(p)
	create := &sesv2.CreateEmailTemplateRequest{TemplateName: name, TemplateContent: content}

	if _, err := s.storage.Account().CreateEmailTemplate(r.Context(), create); err != nil {
		writeStorageError(w, err, templateCodes())

		return
	}

	writeEmptyResult(w, "CreateTemplate")
}

// UpdateTemplate handles the UpdateTemplate action.
func (s *Service) UpdateTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	name, content := templateFields(p)
	update := &sesv2.UpdateEmailTemplateRequest{TemplateContent: content}

	if _, err := s.storage.Account().UpdateEmailTemplate(r.Context(), name, update); err != nil {
		writeStorageError(w, err, templateCodes())

		return
	}

	writeEmptyResult(w, "UpdateTemplate")
}

// GetTemplate handles the GetTemplate action.
func (s *Service) GetTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	template, err := s.storage.Account().GetEmailTemplate(r.Context(), p.text(paramTemplateName))
	if err != nil {
		writeStorageError(w, err, templateCodes())

		return
	}

	result := XMLGetTemplateResult{Template: XMLTemplate{TemplateName: template.Name}}
	if content := template.TemplateContent; content != nil {
		result.Template.SubjectPart, result.Template.TextPart, result.Template.HTMLPart = content.Subject, content.Text, content.HTML
	}

	writeResult(w, "GetTemplate", result)
}

// DeleteTemplate handles the DeleteTemplate action, which succeeds for a
// template that does not exist.
func (s *Service) DeleteTemplate(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	err := s.storage.Account().DeleteEmailTemplate(r.Context(), p.text(paramTemplateName))

	var refused *Error
	if err != nil && (!errors.As(err, &refused) || refused.Code != sesv2.CodeNotFound) {
		writeStorageError(w, err, templateCodes())

		return
	}

	writeEmptyResult(w, "DeleteTemplate")
}

// ListTemplates handles the ListTemplates action.
func (s *Service) ListTemplates(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	size := cmp.Or(p.count(paramMaxItems, maxTemplates), defaultTemplates)

	templates, next, err := s.storage.Account().ListEmailTemplates(r.Context(), p.text(paramNextToken), size)
	if err != nil {
		writeStorageError(w, err, templateCodes())

		return
	}

	result := XMLListTemplatesResult{NextToken: next}
	for _, template := range templates {
		result.TemplatesMetadata.Member = append(result.TemplatesMetadata.Member, XMLTemplateMetadata{
			Name:             template.Name,
			CreatedTimestamp: template.CreatedTimestamp.UTC().Format(time.RFC3339),
		})
	}

	writeResult(w, "ListTemplates", result)
}

// SendTemplatedEmail handles the SendTemplatedEmail action.
func (s *Service) SendTemplatedEmail(w http.ResponseWriter, r *http.Request) {
	p, ok := readParams(w, r)
	if !ok {
		return
	}

	send := templatedEmail(p)
	name := send.Content.Template.TemplateName

	// Looked up first, as a missing template and a missing configuration set
	// have codes of their own.
	if _, err := s.storage.Account().GetEmailTemplate(r.Context(), name); err != nil {
		writeStorageError(w, err, templateCodes())

		return
	}

	messageID, err := s.storage.Account().SendEmail(r.Context(), send)
	if err != nil {
		writeSendError(w, err)

		return
	}

	writeResult(w, "SendTemplatedEmail", XMLSendTemplatedEmailResult{MessageID: messageID})
}

// templatedEmail returns the request of SES v2 that sends what the request of
// SendTemplatedEmail does.
func templatedEmail(p params) *sesv2.SendEmailRequest {
	send := &sesv2.SendEmailRequest{
		FromEmailAddress: p.text("Source"),
		Destination: &sesv2.Destination{
			ToAddresses:  p.list("Destination.ToAddresses"),
			CcAddresses:  p.list("Destination.CcAddresses"),
			BccAddresses: p.list("Destination.BccAddresses"),
		},
		ReplyToAddresses:     p.list("ReplyToAddresses"),
		ConfigurationSetName: p.text(paramConfigurationSetName),
		Content: &sesv2.EmailContent{Template: &sesv2.Template{
			TemplateName: p.text("Template"),
			TemplateData: p.text("TemplateData"),
		}},
	}

	for _, tag := range p.members("Tags") {
		send.EmailTags = append(send.EmailTags, sesv2.MessageTag{Name: tag.text("Name"), Value: tag.text("Value")})
	}

	return send
}
