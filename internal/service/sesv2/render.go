package sesv2

import (
	"bytes"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/http"
	"net/textproto"
	"time"
)

// TestRenderEmailTemplate handles the TestRenderEmailTemplate operation, which
// answers the MIME message that sending the template with the data makes.
func (s *Service) TestRenderEmailTemplate(w http.ResponseWriter, r *http.Request) {
	var req TestRenderEmailTemplateRequest
	if !readRequest(w, r, &req) {
		return
	}

	tmpl, err := s.storage.GetEmailTemplate(r.Context(), r.PathValue("templateName"))
	if err != nil {
		writeStorageError(w, err)

		return
	}

	content, err := renderTemplate(tmpl.TemplateContent, req.TemplateData)
	if err != nil {
		writeError(w, errBadRequest, err.Error(), http.StatusBadRequest)

		return
	}

	message, err := mimeMessage(content, time.Now())
	if err != nil {
		writeStorageError(w, err)

		return
	}

	writeJSONResponse(w, TestRenderEmailTemplateResponse{RenderedTemplate: message})
}

// mimeMessage returns content as a multipart/alternative message.
func mimeMessage(content *EmailTemplateContent, date time.Time) (string, error) {
	var body bytes.Buffer

	parts := multipart.NewWriter(&body)

	for _, part := range []struct{ mediaType, text string }{{"text/plain", content.Text}, {"text/html", content.HTML}} {
		if part.text == "" {
			continue
		}

		if err := writeTextPart(parts, part.mediaType, part.text); err != nil {
			return "", err
		}
	}

	if err := parts.Close(); err != nil {
		return "", fmt.Errorf("failed to close the message: %w", err)
	}

	header := "Date: " + date.Format(time.RFC1123Z) + "\r\n" +
		"Subject: " + mime.QEncoding.Encode("utf-8", content.Subject) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: " + mime.FormatMediaType("multipart/alternative", map[string]string{"boundary": parts.Boundary()}) + "\r\n\r\n"

	return header + body.String(), nil
}

func writeTextPart(parts *multipart.Writer, mediaType, text string) error {
	part, err := parts.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {mediaType + "; charset=UTF-8"},
		"Content-Transfer-Encoding": {"quoted-printable"},
	})
	if err != nil {
		return fmt.Errorf("failed to add a part: %w", err)
	}

	encoder := quotedprintable.NewWriter(part)
	if _, err := io.WriteString(encoder, text); err != nil {
		return fmt.Errorf("failed to encode a part: %w", err)
	}

	if err := encoder.Close(); err != nil {
		return fmt.Errorf("failed to encode a part: %w", err)
	}

	return nil
}
