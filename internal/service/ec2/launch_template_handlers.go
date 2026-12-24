package ec2

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	// DescribeLaunchTemplates and DescribeLaunchTemplateVersions accept a
	// MaxResults of 1 to 200.
	minLaunchTemplateResults = 1
	maxLaunchTemplateResults = 200

	maxDeletedLaunchTemplateVersions = 200
	maxClientTokenLength             = 128
	maxVersionDescriptionLength      = 255

	paramLaunchTemplateID      = "LaunchTemplateId"
	paramLaunchTemplateName    = "LaunchTemplateName"
	paramLaunchTemplateVersion = "LaunchTemplateVersion"
	paramResolveAlias          = "ResolveAlias"

	// launchImageAlias starts an ImageId that names a Systems Manager
	// parameter instead of an AMI.
	launchImageAlias = "resolve:ssm:"

	// Filter names of the launch template describes that other operations
	// also spell.
	launchFilterCreateTime   = "create-time"
	launchFilterImageID      = "image-id"
	launchFilterInstanceType = "instance-type"
	launchFilterKernelID     = "kernel-id"

	errCodeLaunchTemplateNameMalformed = "InvalidLaunchTemplateName.MalformedException"
	launchTemplateVersionDoesNotExist  = "launchTemplateVersionDoesNotExist"
)

var launchTemplateNamePattern = regexp.MustCompile(`^[a-zA-Z0-9().\-/_]{3,128}$`)

// launchTemplateRefFromForm reads the template a request names.
func launchTemplateRefFromForm(form url.Values, prefix string) LaunchTemplateRef {
	return LaunchTemplateRef{
		ID:   form.Get(prefix + paramLaunchTemplateID),
		Name: form.Get(prefix + paramLaunchTemplateName),
	}
}

// clientRequestFromForm reads the client token of a request and a digest of
// the other parameters, which a repeat of the request has to match.
func clientRequestFromForm(form url.Values) (ClientRequest, error) {
	token := form.Get("ClientToken")
	if len(token) > maxClientTokenLength || strings.ContainsFunc(token, func(r rune) bool { return r >= utf8.RuneSelf }) {
		return ClientRequest{}, invalidValue("ClientToken", token)
	}

	params := url.Values{}

	for key, values := range form {
		if key != "Action" && key != "Version" && key != "ClientToken" {
			params[key] = values
		}
	}

	digest := sha256.Sum256([]byte(params.Encode()))

	return ClientRequest{Token: token, Digest: hex.EncodeToString(digest[:])}, nil
}

// launchDataRequest reads and checks what creating a version takes from a
// request: the launch template data, the description and the client token.
func launchDataRequest(form url.Values) (url.Values, string, ClientRequest, error) {
	data := subValues(form, launchDataParam)
	if err := validateLaunchData(data); err != nil {
		return nil, "", ClientRequest{}, err
	}

	description := form.Get("VersionDescription")
	if utf8.RuneCountInString(description) > maxVersionDescriptionLength {
		return nil, "", ClientRequest{}, invalidValue("VersionDescription", description)
	}

	client, err := clientRequestFromForm(form)

	return data, description, client, err
}

// launchTemplateTags reads the tags of a new launch template. A tag
// specification for another resource type is refused.
func launchTemplateTags(form url.Values) ([]Tag, error) {
	for _, spec := range indexedGroups(form, "TagSpecification") {
		if spec["ResourceType"] != resourceTypeLaunchTemplate {
			return nil, invalidValue("TagSpecification.ResourceType", spec["ResourceType"])
		}
	}

	return parseTagSpecificationsForResourceType(form, resourceTypeLaunchTemplate), nil
}

func newLaunchTemplateFromForm(form url.Values) (*NewLaunchTemplate, error) {
	name := form.Get(paramLaunchTemplateName)
	if !launchTemplateNamePattern.MatchString(name) {
		return nil, &Error{
			Code:    errCodeLaunchTemplateNameMalformed,
			Message: fmt.Sprintf("Invalid launch template name: %q", name),
		}
	}

	data, description, client, err := launchDataRequest(form)
	if err != nil {
		return nil, err
	}

	if len(data) == 0 {
		return nil, missingLaunchData()
	}

	tags, err := launchTemplateTags(form)
	if err != nil {
		return nil, err
	}

	return &NewLaunchTemplate{Name: name, Description: description, Tags: tags, Data: data, Client: client}, nil
}

// CreateLaunchTemplate handles the CreateLaunchTemplate action.
func (s *Service) CreateLaunchTemplate(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	if !requireEC2Parameter(w, r.Form.Get(paramLaunchTemplateName) == "", paramLaunchTemplateName) {
		return
	}

	in, err := newLaunchTemplateFromForm(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	t, err := s.storage.CreateLaunchTemplate(r.Context(), in)
	if err != nil {
		handleError(w, err)

		return
	}

	writeLaunchTemplate(w, "CreateLaunchTemplateResponse", t)
}

// CreateLaunchTemplateVersion handles the CreateLaunchTemplateVersion action.
func (s *Service) CreateLaunchTemplateVersion(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	data, description, client, err := launchDataRequest(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	t, v, err := s.storage.CreateLaunchTemplateVersion(r.Context(), &NewLaunchTemplateVersion{
		Template:      launchTemplateRefFromForm(r.Form, ""),
		SourceVersion: r.Form.Get("SourceVersion"),
		Description:   description,
		Data:          data,
		Client:        client,
		ResolveAlias:  r.Form.Get(paramResolveAlias) == valueTrue,
	})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLCreateLaunchTemplateVersionResponse{
		Xmlns:                 ec2XMLNS,
		RequestID:             uuid.New().String(),
		LaunchTemplateVersion: convertToXMLLaunchTemplateVersion(t, v),
	})
}

// checkResolveAlias refuses ResolveAlias for data whose image is a Systems
// Manager parameter: responses do not show the resolved AMI ID, and returning
// the parameter in its place would be a wrong answer.
func checkResolveAlias(resolve bool, data url.Values) error {
	if resolve && strings.HasPrefix(data.Get("ImageId"), launchImageAlias) {
		return unsupportedParameter(paramResolveAlias)
	}

	return nil
}

// launchTemplateFilters are the DescribeLaunchTemplates filters besides
// "tag:<key>", "tag-key" and "tag-value". The reference does not list the last
// one, but the user guide filters resources by it.
var launchTemplateFilters = map[string]func(*LaunchTemplate) []string{
	launchFilterCreateTime: func(t *LaunchTemplate) []string { return []string{formatEC2Time(t.CreateTime)} },
	"launch-template-name": func(t *LaunchTemplate) []string { return []string{t.Name} },
}

func filterLaunchTemplates(templates []*LaunchTemplate, filters map[string][]string) ([]*LaunchTemplate, error) {
	if err := validateTaggedFilterNames(filters, filterNamesOf(launchTemplateFilters, "tag-key", "tag-value")...); err != nil {
		return nil, err
	}

	return slices.DeleteFunc(templates, func(t *LaunchTemplate) bool {
		return !matchFilterValues(filters, func(name string) []string {
			if get, ok := launchTemplateFilters[name]; ok {
				return get(t)
			}

			return tagFilterValues(t.Tags, name)
		})
	}), nil
}

// DescribeLaunchTemplates handles the DescribeLaunchTemplates action.
func (s *Service) DescribeLaunchTemplates(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	templates, next, err := s.describeLaunchTemplates(r)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLLaunchTemplate, 0, len(templates))
	for _, t := range templates {
		items = append(items, convertToXMLLaunchTemplate(t))
	}

	writeEC2XMLResponse(w, XMLDescribeLaunchTemplatesResponse{
		Xmlns:           ec2XMLNS,
		RequestID:       uuid.New().String(),
		LaunchTemplates: items,
		NextToken:       next,
	})
}

func (s *Service) describeLaunchTemplates(r *http.Request) ([]*LaunchTemplate, string, error) {
	page, err := parsePageRequest(r.Form, minLaunchTemplateResults, maxLaunchTemplateResults)
	if err != nil {
		return nil, "", err
	}

	templates, err := s.storage.DescribeLaunchTemplates(r.Context(),
		parseIndexedListFromForm(r.Form, paramLaunchTemplateID),
		parseIndexedListFromForm(r.Form, paramLaunchTemplateName))
	if err != nil {
		return nil, "", fmt.Errorf("describe launch templates failed: %w", err)
	}

	templates, err = filterLaunchTemplates(templates, parseFiltersFromForm(r.Form))
	if err != nil {
		return nil, "", err
	}

	return paginate(templates, func(t *LaunchTemplate) string { return t.Name }, page)
}

// ModifyLaunchTemplate handles the ModifyLaunchTemplate action.
func (s *Service) ModifyLaunchTemplate(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	ref := launchTemplateRefFromForm(r.Form, "")
	ref.Version = r.Form.Get("SetDefaultVersion")

	// The default version is set by number, not by $Latest or $Default.
	if _, err := strconv.ParseInt(ref.Version, 10, 64); ref.Version != "" && err != nil {
		handleError(w, invalidValue("SetDefaultVersion", ref.Version))

		return
	}

	client, err := clientRequestFromForm(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	t, err := s.storage.ModifyLaunchTemplate(r.Context(), ref, client)
	if err != nil {
		handleError(w, err)

		return
	}

	writeLaunchTemplate(w, "ModifyLaunchTemplateResponse", t)
}

// DeleteLaunchTemplate handles the DeleteLaunchTemplate action.
func (s *Service) DeleteLaunchTemplate(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	t, err := s.storage.DeleteLaunchTemplate(r.Context(), launchTemplateRefFromForm(r.Form, ""))
	if err != nil {
		handleError(w, err)

		return
	}

	writeLaunchTemplate(w, "DeleteLaunchTemplateResponse", t)
}

// parseVersionNumbers reads the version numbers DeleteLaunchTemplateVersions
// names, each once.
func parseVersionNumbers(form url.Values) ([]int64, error) {
	raw := parseIndexedListFromForm(form, paramLaunchTemplateVersion)

	switch {
	case len(raw) == 0:
		return nil, &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter " + paramLaunchTemplateVersion,
		}
	case len(raw) > maxDeletedLaunchTemplateVersions:
		return nil, invalidValue(paramLaunchTemplateVersion, strconv.Itoa(len(raw))+" versions")
	}

	numbers := make([]int64, 0, len(raw))

	for _, v := range raw {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			return nil, invalidValue(paramLaunchTemplateVersion, v)
		}

		if !slices.Contains(numbers, n) {
			numbers = append(numbers, n)
		}
	}

	return numbers, nil
}

// DeleteLaunchTemplateVersions handles the DeleteLaunchTemplateVersions action.
func (s *Service) DeleteLaunchTemplateVersions(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	numbers, err := parseVersionNumbers(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	t, deleted, missing, err := s.storage.DeleteLaunchTemplateVersions(r.Context(), launchTemplateRefFromForm(r.Form, ""), numbers)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := XMLDeleteLaunchTemplateVersionsResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String()}

	for _, n := range deleted {
		resp.Successful = append(resp.Successful, XMLDeletedLaunchTemplateVersion{
			LaunchTemplateID: t.ID, LaunchTemplateName: t.Name, VersionNumber: n,
		})
	}

	for _, n := range missing {
		resp.Unsuccessful = append(resp.Unsuccessful, XMLDeletedLaunchTemplateVersion{
			LaunchTemplateID: t.ID, LaunchTemplateName: t.Name, VersionNumber: n,
			ResponseError: &XMLLaunchTemplateError{
				Code:    launchTemplateVersionDoesNotExist,
				Message: "The launch template version does not exist.",
			},
		})
	}

	writeEC2XMLResponse(w, resp)
}

func convertToXMLLaunchTemplate(t *LaunchTemplate) XMLLaunchTemplate {
	out := XMLLaunchTemplate{
		CreateTime:           formatEC2Time(t.CreateTime),
		CreatedBy:            t.CreatedBy,
		DefaultVersionNumber: t.DefaultVersion,
		LatestVersionNumber:  t.latestVersion(),
		LaunchTemplateID:     t.ID,
		LaunchTemplateName:   t.Name,
	}

	if len(t.Tags) > 0 {
		tags := convertToXMLTagSet(t.Tags)
		out.TagSet = &tags
	}

	return out
}

func convertToXMLLaunchTemplateVersion(t *LaunchTemplate, v *LaunchTemplateVersion) XMLLaunchTemplateVersion {
	return XMLLaunchTemplateVersion{
		CreateTime:         formatEC2Time(v.CreateTime),
		CreatedBy:          v.CreatedBy,
		DefaultVersion:     v.Number == t.DefaultVersion,
		LaunchTemplateData: launchDataXML{values: v.Data},
		LaunchTemplateID:   t.ID,
		LaunchTemplateName: t.Name,
		VersionDescription: v.Description,
		VersionNumber:      v.Number,
	}
}

func writeLaunchTemplate(w http.ResponseWriter, element string, t *LaunchTemplate) {
	writeEC2XMLResponse(w, XMLLaunchTemplateResponse{
		XMLName:        xml.Name{Local: element},
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		LaunchTemplate: convertToXMLLaunchTemplate(t),
	})
}
