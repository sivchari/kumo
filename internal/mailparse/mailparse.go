// Package mailparse reads what a raw MIME message shows its reader.
package mailparse

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"

	"golang.org/x/text/encoding/htmlindex"
)

const (
	typeText = "text/plain"
	typeHTML = "text/html"
)

// Message is the readable content of a raw message, with transfer encodings,
// charsets and encoded words decoded.
type Message struct {
	// From is the sender's address without the display name, or the header as
	// written if it is not an address.
	From        string
	To, Cc, Bcc []string
	Subject     string
	// Text and HTML are the first plain text and HTML bodies that are not
	// attachments.
	Text, HTML string
	// ConfigurationSet is the set that the X-SES-CONFIGURATION-SET header
	// names, which tells SES how to send the message.
	ConfigurationSet string
}

// Parse reads an RFC 5322 message. A message whose header cannot be read gives
// a zero Message.
func Parse(data []byte) Message {
	raw, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return Message{}
	}

	m := Message{
		From:    Address(raw.Header.Get("From")),
		To:      addresses(raw.Header.Get("To")),
		Cc:      addresses(raw.Header.Get("Cc")),
		Bcc:     addresses(raw.Header.Get("Bcc")),
		Subject: decodeHeader(raw.Header.Get("Subject")),

		ConfigurationSet: strings.TrimSpace(raw.Header.Get("X-SES-CONFIGURATION-SET")),
	}
	m.read(textproto.MIMEHeader(raw.Header), raw.Body, true)

	return m
}

// Address returns the address of a single mailbox such as "Name <a@example.com>",
// or value unchanged if it is not one.
func Address(value string) string {
	parser := &mail.AddressParser{WordDecoder: wordDecoder()}

	address, err := parser.Parse(value)
	if err != nil {
		return value
	}

	return address.Address
}

// addresses returns the addresses of an address list header.
func addresses(value string) []string {
	parser := &mail.AddressParser{WordDecoder: wordDecoder()}

	list, err := parser.ParseList(value)
	if err != nil {
		return nil
	}

	result := make([]string, 0, len(list))
	for _, address := range list {
		result = append(result, address.Address)
	}

	return result
}

// read takes the bodies of one MIME entity and of the parts inside it. The
// message itself (top) is read as text whatever its type.
func (m *Message) read(header textproto.MIMEHeader, body io.Reader, top bool) {
	mediaType, params, err := mime.ParseMediaType(header.Get("Content-Type"))

	if disposition, _, _ := mime.ParseMediaType(header.Get("Content-Disposition")); disposition == "attachment" && !top {
		return
	}

	if err == nil && strings.HasPrefix(mediaType, "multipart/") {
		parts := multipart.NewReader(body, params["boundary"])

		for {
			// NextPart would decode quoted-printable itself and drop the header.
			part, err := parts.NextRawPart()
			if err != nil {
				return
			}

			m.read(part.Header, part, false)
		}
	}

	target := &m.Text

	switch {
	case mediaType == typeHTML:
		target = &m.HTML
	case !top && mediaType != "" && mediaType != typeText:
		return
	}

	if *target == "" {
		*target = decodeBody(header.Get("Content-Transfer-Encoding"), params["charset"], body)
	}
}

// decodeBody returns the body as UTF-8. Content that does not match its
// declared transfer encoding is returned as it is.
func decodeBody(transferEncoding, charset string, body io.Reader) string {
	data, err := io.ReadAll(body)
	if err != nil {
		return ""
	}

	var decoder io.Reader

	switch strings.ToLower(strings.TrimSpace(transferEncoding)) {
	case "base64":
		decoder = base64.NewDecoder(base64.StdEncoding, bytes.NewReader(data))
	case "quoted-printable":
		decoder = quotedprintable.NewReader(bytes.NewReader(data))
	}

	if decoder != nil {
		if decoded, err := io.ReadAll(decoder); err == nil {
			data = decoded
		}
	}

	converted, err := io.ReadAll(charsetReader(charset, bytes.NewReader(data)))
	if err != nil {
		return string(data)
	}

	return string(converted)
}

// decodeHeader decodes the encoded words of a header value.
func decodeHeader(value string) string {
	decoded, err := wordDecoder().DecodeHeader(value)
	if err != nil {
		return value
	}

	return decoded
}

func wordDecoder() *mime.WordDecoder {
	return &mime.WordDecoder{
		CharsetReader: func(charset string, input io.Reader) (io.Reader, error) {
			return charsetReader(charset, input), nil
		},
	}
}

// charsetReader converts input from charset to UTF-8. An unknown charset is
// passed on as it is, so that no text or recipient is lost over it.
func charsetReader(charset string, input io.Reader) io.Reader {
	switch strings.ToLower(charset) {
	// Bytes outside ASCII under these names are most likely already UTF-8.
	case "", "utf-8", "us-ascii":
		return input
	}

	encoding, err := htmlindex.Get(charset)
	if err != nil {
		return input
	}

	return encoding.NewDecoder().Reader(input)
}
