package iam

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxSAMLProviderNameLength = 128
	minSAMLMetadataLength     = 1000
	maxSAMLMetadataLength     = 10000000
)

var samlProviderNamePattern = regexp.MustCompile(`^[\w.-]+$`)

// SAMLProvider is a SAML 2.0 identity provider.
type SAMLProvider struct {
	Arn                  string
	UUID                 string
	SAMLMetadataDocument string
	CreateDate           time.Time
	// ValidUntil is the validUntil of the metadata, nil when it has none.
	ValidUntil *time.Time
	Tags       []Tag
}

// SAMLProviderListEntry is a SAML provider as listings report it.
type SAMLProviderListEntry struct {
	Arn        string     `xml:"Arn"`
	ValidUntil *time.Time `xml:"ValidUntil,omitempty"`
	CreateDate time.Time  `xml:"CreateDate"`
}

// CreateSAMLProviderResult holds the ARN of the new provider.
type CreateSAMLProviderResult struct {
	SAMLProviderArn string `xml:"SAMLProviderArn"`
	Tags            []Tag  `xml:"Tags>member,omitempty"`
}

// CreateSAMLProviderResponse represents a CreateSAMLProvider response.
type CreateSAMLProviderResponse struct {
	CreateSAMLProviderResult CreateSAMLProviderResult `xml:"CreateSAMLProviderResult"`
	ResponseMetadata         ResponseMetadata         `xml:"ResponseMetadata"`
}

// GetSAMLProviderResult describes a provider.
type GetSAMLProviderResult struct {
	SAMLProviderUUID     string     `xml:"SAMLProviderUUID"`
	SAMLMetadataDocument string     `xml:"SAMLMetadataDocument"`
	CreateDate           time.Time  `xml:"CreateDate"`
	ValidUntil           *time.Time `xml:"ValidUntil,omitempty"`
	Tags                 []Tag      `xml:"Tags>member,omitempty"`
}

// GetSAMLProviderResponse represents a GetSAMLProvider response.
type GetSAMLProviderResponse struct {
	GetSAMLProviderResult GetSAMLProviderResult `xml:"GetSAMLProviderResult"`
	ResponseMetadata      ResponseMetadata      `xml:"ResponseMetadata"`
}

// UpdateSAMLProviderResult holds the ARN of the updated provider.
type UpdateSAMLProviderResult struct {
	SAMLProviderArn string `xml:"SAMLProviderArn"`
}

// UpdateSAMLProviderResponse represents an UpdateSAMLProvider response.
type UpdateSAMLProviderResponse struct {
	UpdateSAMLProviderResult UpdateSAMLProviderResult `xml:"UpdateSAMLProviderResult"`
	ResponseMetadata         ResponseMetadata         `xml:"ResponseMetadata"`
}

// TagSAMLProviderResponse represents a TagSAMLProvider response.
type TagSAMLProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UntagSAMLProviderResponse represents an UntagSAMLProvider response.
type UntagSAMLProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListSAMLProviderTagsResponse represents a ListSAMLProviderTags response.
type ListSAMLProviderTagsResponse struct {
	ListSAMLProviderTagsResult ResourceTags     `xml:"ListSAMLProviderTagsResult"`
	ResponseMetadata           ResponseMetadata `xml:"ResponseMetadata"`
}

// DeleteSAMLProviderResponse represents a DeleteSAMLProvider response.
type DeleteSAMLProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListSAMLProvidersResult holds every SAML provider.
type ListSAMLProvidersResult struct {
	SAMLProviderList Members[SAMLProviderListEntry] `xml:"SAMLProviderList"`
}

// ListSAMLProvidersResponse represents a ListSAMLProviders response.
type ListSAMLProvidersResponse struct {
	ListSAMLProvidersResult ListSAMLProvidersResult `xml:"ListSAMLProvidersResult"`
	ResponseMetadata        ResponseMetadata        `xml:"ResponseMetadata"`
}

func noSuchSAMLProvider(arn string) *Error {
	return &Error{Code: errNoSuchEntity, Message: fmt.Sprintf("SAMLProvider %s does not exist.", arn)}
}

// samlMetadata is what kumo reads of SAML metadata.
type samlMetadata struct {
	root       string
	validUntil string
}

// readSAMLMetadata reads a whole document, and reports whether it is well
// formed.
func readSAMLMetadata(document string) (samlMetadata, bool) {
	var metadata samlMetadata

	decoder := xml.NewDecoder(io.LimitReader(strings.NewReader(document), maxSAMLMetadataLength*utf8.UTFMax))

	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return metadata, true
		}

		if err != nil {
			return samlMetadata{}, false
		}

		start, ok := token.(xml.StartElement)
		if !ok || metadata.root != "" {
			continue
		}

		metadata.root = start.Name.Local

		for _, attr := range start.Attr {
			if attr.Name.Local == "validUntil" {
				metadata.validUntil = attr.Value
			}
		}
	}
}

// parseSAMLMetadata checks that a document is SAML metadata and reads its root
// element.
func parseSAMLMetadata(document string) (samlMetadata, *Error) {
	switch n := utf8.RuneCountInString(document); {
	case n == 0:
		return samlMetadata{}, missingParam("SAMLMetadataDocument")
	case n < minSAMLMetadataLength:
		return samlMetadata{}, validationFailure("SAMLMetadataDocument", "****", "Member must have length greater than or equal to 1000")
	case n > maxSAMLMetadataLength:
		return samlMetadata{}, validationFailure("SAMLMetadataDocument", "****", "Member must have length less than or equal to 10000000")
	}

	metadata, ok := readSAMLMetadata(document)
	if !ok || (metadata.root != "EntityDescriptor" && metadata.root != "EntitiesDescriptor") {
		return samlMetadata{}, &Error{Code: errInvalidInput, Message: "Failed to parse metadata."}
	}

	return metadata, nil
}

// expiry returns the validUntil of the metadata, nil when it names none.
func (m samlMetadata) expiry() *time.Time {
	until, err := time.Parse(time.RFC3339, m.validUntil)
	if err != nil {
		return nil
	}

	return &until
}

// copySAMLProvider returns a SAMLProvider that shares no mutable state with p.
func copySAMLProvider(p *SAMLProvider) *SAMLProvider {
	out := *p
	out.Tags = slices.Clone(p.Tags)

	return &out
}

// CreateSAMLProvider registers a provider under a name no other has.
func (s *MemoryStorage) CreateSAMLProvider(_ context.Context, name, document string, validUntil *time.Time, tags []Tag) (*SAMLProvider, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	arn := fmt.Sprintf("arn:aws:iam::%s:saml-provider/%s", s.accountID, name)
	if _, _, exists := findName(s.SAMLProviders, arn); exists {
		return nil, &Error{Code: errEntityAlreadyExists, Message: fmt.Sprintf("SAMLProvider %s already exists.", name)}
	}

	provider := &SAMLProvider{
		Arn:                  arn,
		UUID:                 generateLongID(),
		SAMLMetadataDocument: document,
		CreateDate:           time.Now().UTC(),
		ValidUntil:           validUntil,
		Tags:                 tags,
	}
	s.SAMLProviders[arn] = provider

	s.saveLocked()

	return copySAMLProvider(provider), nil
}

// GetSAMLProvider returns a provider.
func (s *MemoryStorage) GetSAMLProvider(_ context.Context, arn string) (*SAMLProvider, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	provider, ok := s.SAMLProviders[arn]
	if !ok {
		return nil, noSuchSAMLProvider(arn)
	}

	return copySAMLProvider(provider), nil
}

// UpdateSAMLProvider replaces the metadata of a provider.
func (s *MemoryStorage) UpdateSAMLProvider(_ context.Context, arn, document string, validUntil *time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	provider, ok := s.SAMLProviders[arn]
	if !ok {
		return noSuchSAMLProvider(arn)
	}

	provider.SAMLMetadataDocument, provider.ValidUntil = document, validUntil

	s.saveLocked()

	return nil
}

// DeleteSAMLProvider deletes a provider.
func (s *MemoryStorage) DeleteSAMLProvider(_ context.Context, arn string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.SAMLProviders[arn]; !ok {
		return noSuchSAMLProvider(arn)
	}

	delete(s.SAMLProviders, arn)

	s.saveLocked()

	return nil
}

// ListSAMLProviders lists the providers in ARN order.
func (s *MemoryStorage) ListSAMLProviders(_ context.Context) ([]SAMLProviderListEntry, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries := make([]SAMLProviderListEntry, 0, len(s.SAMLProviders))

	for _, arn := range slices.Sorted(maps.Keys(s.SAMLProviders)) {
		p := s.SAMLProviders[arn]
		entries = append(entries, SAMLProviderListEntry{Arn: p.Arn, ValidUntil: p.ValidUntil, CreateDate: p.CreateDate})
	}

	return entries, nil
}

// CreateSAMLProvider handles the CreateSAMLProvider action.
func (s *Service) CreateSAMLProvider(w http.ResponseWriter, r *http.Request) {
	name, document, tags := getFormValue(r, "Name"), getFormValue(r, "SAMLMetadataDocument"), parseTags(r)

	var nameErr *Error

	switch {
	case name == "":
		nameErr = missingParam("Name")
	case len(name) > maxSAMLProviderNameLength:
		nameErr = validationFailure("Name", name, "Member must have length less than or equal to 128")
	case !samlProviderNamePattern.MatchString(name):
		nameErr = validationFailure("Name", name, `Member must satisfy regular expression pattern: [\w._-]+`)
	}

	metadata, documentErr := parseSAMLMetadata(document)
	if !checkParams(w, nameErr, documentErr, validateOptionalTags(tags)) {
		return
	}

	provider, err := s.storage.CreateSAMLProvider(r.Context(), name, document, metadata.expiry(), tags)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, CreateSAMLProviderResponse{
		CreateSAMLProviderResult: CreateSAMLProviderResult{SAMLProviderArn: provider.Arn, Tags: provider.Tags},
		ResponseMetadata:         newMetadata(),
	})
}

// GetSAMLProvider handles the GetSAMLProvider action.
func (s *Service) GetSAMLProvider(w http.ResponseWriter, r *http.Request) {
	arn := getFormValue(r, "SAMLProviderArn")
	if !checkParams(w, validateArn("SAMLProviderArn", arn)) {
		return
	}

	provider, err := s.storage.GetSAMLProvider(r.Context(), arn)
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, GetSAMLProviderResponse{
		GetSAMLProviderResult: GetSAMLProviderResult{
			SAMLProviderUUID:     provider.UUID,
			SAMLMetadataDocument: provider.SAMLMetadataDocument,
			CreateDate:           provider.CreateDate,
			ValidUntil:           provider.ValidUntil,
			Tags:                 provider.Tags,
		},
		ResponseMetadata: newMetadata(),
	})
}

// UpdateSAMLProvider handles the UpdateSAMLProvider action.
func (s *Service) UpdateSAMLProvider(w http.ResponseWriter, r *http.Request) {
	arn, document := getFormValue(r, "SAMLProviderArn"), getFormValue(r, "SAMLMetadataDocument")
	metadata, documentErr := parseSAMLMetadata(document)

	if !checkParams(w, validateArn("SAMLProviderArn", arn), documentErr) {
		return
	}

	if err := s.storage.UpdateSAMLProvider(r.Context(), arn, document, metadata.expiry()); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, UpdateSAMLProviderResponse{
		UpdateSAMLProviderResult: UpdateSAMLProviderResult{SAMLProviderArn: arn},
		ResponseMetadata:         newMetadata(),
	})
}

// DeleteSAMLProvider handles the DeleteSAMLProvider action.
func (s *Service) DeleteSAMLProvider(w http.ResponseWriter, r *http.Request) {
	arn := getFormValue(r, "SAMLProviderArn")
	if !checkParams(w, validateArn("SAMLProviderArn", arn)) {
		return
	}

	if err := s.storage.DeleteSAMLProvider(r.Context(), arn); err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, DeleteSAMLProviderResponse{ResponseMetadata: newMetadata()})
}

// TagSAMLProvider handles the TagSAMLProvider action.
func (s *Service) TagSAMLProvider(w http.ResponseWriter, r *http.Request) {
	if s.tagResource(w, r, samlMember) {
		writeIAMXMLResponse(w, TagSAMLProviderResponse{ResponseMetadata: newMetadata()})
	}
}

// UntagSAMLProvider handles the UntagSAMLProvider action.
func (s *Service) UntagSAMLProvider(w http.ResponseWriter, r *http.Request) {
	if s.untagResource(w, r, samlMember) {
		writeIAMXMLResponse(w, UntagSAMLProviderResponse{ResponseMetadata: newMetadata()})
	}
}

// ListSAMLProviderTags handles the ListSAMLProviderTags action.
func (s *Service) ListSAMLProviderTags(w http.ResponseWriter, r *http.Request) {
	if tags, ok := s.listResourceTags(w, r, samlMember); ok {
		writeIAMXMLResponse(w, ListSAMLProviderTagsResponse{ListSAMLProviderTagsResult: tags, ResponseMetadata: newMetadata()})
	}
}

// ListSAMLProviders handles the ListSAMLProviders action.
func (s *Service) ListSAMLProviders(w http.ResponseWriter, r *http.Request) {
	entries, err := s.storage.ListSAMLProviders(r.Context())
	if err != nil {
		handleIAMError(w, err)

		return
	}

	writeIAMXMLResponse(w, ListSAMLProvidersResponse{
		ListSAMLProvidersResult: ListSAMLProvidersResult{SAMLProviderList: Members[SAMLProviderListEntry]{Items: entries}},
		ResponseMetadata:        newMetadata(),
	})
}
