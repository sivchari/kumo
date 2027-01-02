package iam

import (
	"context"
	"net/http"
	"strings"
)

// TaggedResource names a kind of IAM entity, besides users and roles, that
// carries tags.
type TaggedResource int

// The kinds of TaggedResource: an instance profile is identified by its name,
// an MFA device by its serial number and the others by their ARN.
const (
	TaggedPolicy TaggedResource = iota + 1
	TaggedInstanceProfile
	TaggedOIDCProvider
	TaggedSAMLProvider
	TaggedMFADevice
)

// ResourceTags is one page of the tags of a resource.
type ResourceTags struct {
	Tags        Members[Tag] `xml:"Tags"`
	IsTruncated bool         `xml:"IsTruncated"`
	Marker      string       `xml:"Marker,omitempty"`
}

// TagPolicyResponse represents a TagPolicy response.
type TagPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UntagPolicyResponse represents an UntagPolicy response.
type UntagPolicyResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListPolicyTagsResponse represents a ListPolicyTags response.
type ListPolicyTagsResponse struct {
	ListPolicyTagsResult ResourceTags     `xml:"ListPolicyTagsResult"`
	ResponseMetadata     ResponseMetadata `xml:"ResponseMetadata"`
}

// TagInstanceProfileResponse represents a TagInstanceProfile response.
type TagInstanceProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UntagInstanceProfileResponse represents an UntagInstanceProfile response.
type UntagInstanceProfileResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListInstanceProfileTagsResponse represents a ListInstanceProfileTags
// response.
type ListInstanceProfileTagsResponse struct {
	ListInstanceProfileTagsResult ResourceTags     `xml:"ListInstanceProfileTagsResult"`
	ResponseMetadata              ResponseMetadata `xml:"ResponseMetadata"`
}

// TagOpenIDConnectProviderResponse represents a TagOpenIDConnectProvider
// response.
type TagOpenIDConnectProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// UntagOpenIDConnectProviderResponse represents an UntagOpenIDConnectProvider
// response.
type UntagOpenIDConnectProviderResponse struct {
	ResponseMetadata ResponseMetadata `xml:"ResponseMetadata"`
}

// ListOpenIDConnectProviderTagsResponse represents a
// ListOpenIDConnectProviderTags response.
type ListOpenIDConnectProviderTagsResponse struct {
	ListOpenIDConnectProviderTagsResult ResourceTags     `xml:"ListOpenIDConnectProviderTagsResult"`
	ResponseMetadata                    ResponseMetadata `xml:"ResponseMetadata"`
}

// tagsLocked returns where the tags of the resource are stored, with the key it
// is stored under; the caller must hold s.mu.
func (s *MemoryStorage) tagsLocked(kind TaggedResource, id string) (*[]Tag, string, error) {
	switch kind {
	case TaggedPolicy:
		if policy, ok := s.Policies[id]; ok {
			return &policy.Tags, id, nil
		}

		return nil, "", noSuchPolicy(id)
	case TaggedInstanceProfile:
		key, profile, err := s.profileLocked(id)
		if err != nil {
			return nil, "", err
		}

		return &profile.Tags, key, nil
	case TaggedOIDCProvider:
		if provider, ok := s.OIDCProviders[id]; ok {
			return &provider.Tags, id, nil
		}
	case TaggedSAMLProvider:
		if provider, ok := s.SAMLProviders[id]; ok {
			return &provider.Tags, id, nil
		}

		return nil, "", noSuchSAMLProvider(id)
	case TaggedMFADevice:
		if device, ok := s.MFADevices[id]; ok {
			return &device.Tags, id, nil
		}

		return nil, "", noSuchMFADevice(id)
	}

	return nil, "", noSuchProvider(id)
}

// quota is the name IAM gives the tag limit of the kind.
func (k TaggedResource) quota() string {
	switch k {
	case TaggedPolicy:
		return "PolicyTags"
	case TaggedInstanceProfile:
		return "InstanceProfileTags"
	case TaggedOIDCProvider:
		return "OpenIDConnectProviderTags"
	case TaggedSAMLProvider:
		return "SAMLProviderTags"
	case TaggedMFADevice:
		return "MFADeviceTags"
	}

	return ""
}

// TagResource upserts tags on a resource by case-insensitive key.
func (s *MemoryStorage) TagResource(_ context.Context, kind TaggedResource, id string, tags []Tag) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	stored, _, err := s.tagsLocked(kind, id)
	if err != nil {
		return err
	}

	merged, err := mergeTags(*stored, tags, kind.quota())
	if err != nil {
		return err
	}

	*stored = merged

	s.saveLocked()

	return nil
}

// UntagResource removes the tags named by tagKeys from a resource.
func (s *MemoryStorage) UntagResource(_ context.Context, kind TaggedResource, id string, tagKeys []string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	stored, _, err := s.tagsLocked(kind, id)
	if err != nil {
		return err
	}

	*stored = removeTags(*stored, tagKeys)

	s.saveLocked()

	return nil
}

// ListResourceTags lists the tags of a resource.
func (s *MemoryStorage) ListResourceTags(_ context.Context, kind TaggedResource, id string, page PageRequest) ([]Tag, PageInfo, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	stored, key, err := s.tagsLocked(kind, id)
	if err != nil {
		return nil, PageInfo{}, err
	}

	return paginateTags(*stored, strings.ToLower(kind.quota())+":"+key, page)
}

// taggedMember is the request member that identifies a TaggedResource.
type taggedMember struct {
	kind     TaggedResource
	name     string
	validate func(value string) *Error
}

var (
	policyMember  = taggedMember{kind: TaggedPolicy, name: "PolicyArn", validate: validatePolicyArn}
	profileMember = taggedMember{kind: TaggedInstanceProfile, name: "InstanceProfileName", validate: func(v string) *Error {
		return validateName("InstanceProfileName", v)
	}}
	providerMember = taggedMember{kind: TaggedOIDCProvider, name: "OpenIDConnectProviderArn", validate: func(v string) *Error {
		return validateArn("OpenIDConnectProviderArn", v)
	}}
	samlMember = taggedMember{kind: TaggedSAMLProvider, name: "SAMLProviderArn", validate: func(v string) *Error {
		return validateArn("SAMLProviderArn", v)
	}}
	mfaMember = taggedMember{kind: TaggedMFADevice, name: "SerialNumber", validate: validateSerialNumber}
)

// tagResource applies a tagging request, and reports whether it succeeded; a
// failure is already answered.
func (s *Service) tagResource(w http.ResponseWriter, r *http.Request, member taggedMember) bool {
	id, tags := getFormValue(r, member.name), parseTags(r)
	if !checkParams(w, member.validate(id), validateTags(tags)) {
		return false
	}

	if err := s.storage.TagResource(r.Context(), member.kind, id, tags); err != nil {
		handleIAMError(w, err)

		return false
	}

	return true
}

// untagResource is tagResource for an untagging request.
func (s *Service) untagResource(w http.ResponseWriter, r *http.Request, member taggedMember) bool {
	id, keys := getFormValue(r, member.name), parseStringList(r, "TagKeys")
	if !checkParams(w, member.validate(id), validateTagKeys(keys)) {
		return false
	}

	if err := s.storage.UntagResource(r.Context(), member.kind, id, keys); err != nil {
		handleIAMError(w, err)

		return false
	}

	return true
}

// listResourceTags is tagResource for a request listing tags.
func (s *Service) listResourceTags(w http.ResponseWriter, r *http.Request, member taggedMember) (ResourceTags, bool) {
	id := getFormValue(r, member.name)
	page, pageErr := pageRequestFrom(r)

	if !checkParams(w, member.validate(id), pageErr) {
		return ResourceTags{}, false
	}

	tags, info, err := s.storage.ListResourceTags(r.Context(), member.kind, id, page)
	if err != nil {
		handleIAMError(w, err)

		return ResourceTags{}, false
	}

	return ResourceTags{Tags: Members[Tag]{Items: tags}, IsTruncated: info.IsTruncated, Marker: info.Marker}, true
}

// TagPolicy handles the TagPolicy action.
func (s *Service) TagPolicy(w http.ResponseWriter, r *http.Request) {
	if s.tagResource(w, r, policyMember) {
		writeIAMXMLResponse(w, TagPolicyResponse{ResponseMetadata: newMetadata()})
	}
}

// UntagPolicy handles the UntagPolicy action.
func (s *Service) UntagPolicy(w http.ResponseWriter, r *http.Request) {
	if s.untagResource(w, r, policyMember) {
		writeIAMXMLResponse(w, UntagPolicyResponse{ResponseMetadata: newMetadata()})
	}
}

// ListPolicyTags handles the ListPolicyTags action.
func (s *Service) ListPolicyTags(w http.ResponseWriter, r *http.Request) {
	if tags, ok := s.listResourceTags(w, r, policyMember); ok {
		writeIAMXMLResponse(w, ListPolicyTagsResponse{ListPolicyTagsResult: tags, ResponseMetadata: newMetadata()})
	}
}

// TagInstanceProfile handles the TagInstanceProfile action.
func (s *Service) TagInstanceProfile(w http.ResponseWriter, r *http.Request) {
	if s.tagResource(w, r, profileMember) {
		writeIAMXMLResponse(w, TagInstanceProfileResponse{ResponseMetadata: newMetadata()})
	}
}

// UntagInstanceProfile handles the UntagInstanceProfile action.
func (s *Service) UntagInstanceProfile(w http.ResponseWriter, r *http.Request) {
	if s.untagResource(w, r, profileMember) {
		writeIAMXMLResponse(w, UntagInstanceProfileResponse{ResponseMetadata: newMetadata()})
	}
}

// ListInstanceProfileTags handles the ListInstanceProfileTags action.
func (s *Service) ListInstanceProfileTags(w http.ResponseWriter, r *http.Request) {
	if tags, ok := s.listResourceTags(w, r, profileMember); ok {
		writeIAMXMLResponse(w, ListInstanceProfileTagsResponse{ListInstanceProfileTagsResult: tags, ResponseMetadata: newMetadata()})
	}
}

// TagOpenIDConnectProvider handles the TagOpenIDConnectProvider action.
func (s *Service) TagOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	if s.tagResource(w, r, providerMember) {
		writeIAMXMLResponse(w, TagOpenIDConnectProviderResponse{ResponseMetadata: newMetadata()})
	}
}

// UntagOpenIDConnectProvider handles the UntagOpenIDConnectProvider action.
func (s *Service) UntagOpenIDConnectProvider(w http.ResponseWriter, r *http.Request) {
	if s.untagResource(w, r, providerMember) {
		writeIAMXMLResponse(w, UntagOpenIDConnectProviderResponse{ResponseMetadata: newMetadata()})
	}
}

// ListOpenIDConnectProviderTags handles the ListOpenIDConnectProviderTags
// action.
func (s *Service) ListOpenIDConnectProviderTags(w http.ResponseWriter, r *http.Request) {
	if tags, ok := s.listResourceTags(w, r, providerMember); ok {
		writeIAMXMLResponse(w, ListOpenIDConnectProviderTagsResponse{
			ListOpenIDConnectProviderTagsResult: tags, ResponseMetadata: newMetadata(),
		})
	}
}
