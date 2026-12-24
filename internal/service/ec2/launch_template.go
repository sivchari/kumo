package ec2

import (
	"context"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

const (
	launchTemplateIDPrefix     = "lt-"
	resourceTypeLaunchTemplate = "launch-template"

	launchTemplateVersionLatest  = "$Latest"
	launchTemplateVersionDefault = "$Default"

	errCodeLaunchTemplateIDMalformed     = "InvalidLaunchTemplateId.Malformed"
	errCodeLaunchTemplateIDNotFound      = "InvalidLaunchTemplateId.NotFound"
	errCodeLaunchTemplateVersionNotFound = "InvalidLaunchTemplateId.VersionNotFound"
	errCodeLaunchTemplateNameExists      = "InvalidLaunchTemplateName.AlreadyExistsException"
	errCodeLaunchTemplateNameNotFound    = "InvalidLaunchTemplateName.NotFoundException"
	errCodeIdempotentParameterMismatch   = "IdempotentParameterMismatch"

	claimCreateLaunchTemplate        = "CreateLaunchTemplate"
	claimCreateLaunchTemplateVersion = "CreateLaunchTemplateVersion"
	claimModifyLaunchTemplate        = "ModifyLaunchTemplate"
)

var launchTemplateIDPattern = regexp.MustCompile(`^lt-[0-9a-f]{17}$`)

// LaunchTemplate is a launch template and its versions.
type LaunchTemplate struct {
	ID             string
	Name           string
	CreateTime     time.Time
	CreatedBy      string
	DefaultVersion int64
	// LastVersion is the highest version number ever given; the number of a
	// deleted version is not used again.
	LastVersion int64
	Tags        []Tag
	Versions    map[int64]*LaunchTemplateVersion
}

// LaunchTemplateVersion is one immutable version of a launch template.
type LaunchTemplateVersion struct {
	Number      int64
	Description string
	CreateTime  time.Time
	CreatedBy   string
	// Data are the LaunchTemplateData.* parameters of the request, without
	// that prefix.
	Data url.Values
}

// LaunchTemplateRef names a launch template by its ID or its name, and
// optionally one of its versions: a number, $Latest or $Default.
type LaunchTemplateRef struct {
	ID      string
	Name    string
	Version string
}

// ClientRequest identifies a request a client may send again.
type ClientRequest struct {
	Token string
	// Digest tells requests with the same token apart.
	Digest string
}

// launchTemplateClaim is what a client token was first used for.
type launchTemplateClaim struct {
	Digest     string
	TemplateID string
	Version    int64
}

// NewLaunchTemplate is a launch template to create.
type NewLaunchTemplate struct {
	Name        string
	Description string
	Tags        []Tag
	Data        url.Values
	Client      ClientRequest
}

// NewLaunchTemplateVersion is a launch template version to create.
type NewLaunchTemplateVersion struct {
	Template LaunchTemplateRef
	// SourceVersion is the version the new one inherits from, if any.
	SourceVersion string
	Description   string
	Data          url.Values
	Client        ClientRequest
	// ResolveAlias asks for the AMI ID an image alias of the new version
	// names.
	ResolveAlias bool
}

// latestVersion is the highest version number the template still holds.
func (t *LaunchTemplate) latestVersion() int64 {
	return slices.Max(slices.Collect(maps.Keys(t.Versions)))
}

// versionNumber resolves a version specification; an empty one is the default.
func (t *LaunchTemplate) versionNumber(spec string) (int64, error) {
	switch spec {
	case "", launchTemplateVersionDefault:
		return t.DefaultVersion, nil
	case launchTemplateVersionLatest:
		return t.latestVersion(), nil
	}

	n, err := strconv.ParseInt(spec, 10, 64)
	if err != nil {
		return 0, invalidValue("LaunchTemplateVersion", spec)
	}

	if _, ok := t.Versions[n]; !ok {
		return 0, &Error{
			Code:    errCodeLaunchTemplateVersionNotFound,
			Message: fmt.Sprintf("Could not find the specified version %d for the launch template with ID %s.", n, t.ID),
		}
	}

	return n, nil
}

// clone returns a copy that shares no mutable state with the template.
func (t *LaunchTemplate) clone() *LaunchTemplate {
	out := *t
	out.Tags = slices.Clone(t.Tags)
	out.Versions = maps.Clone(t.Versions)

	return &out
}

// newVersionLocked adds the next version to the template. The caller must hold
// the lock.
func (t *LaunchTemplate) newVersionLocked(description string, data url.Values) *LaunchTemplateVersion {
	t.LastVersion++

	v := &LaunchTemplateVersion{
		Number:      t.LastVersion,
		Description: description,
		CreateTime:  time.Now().UTC(),
		CreatedBy:   callerARN(),
		Data:        data,
	}
	t.Versions[v.Number] = v

	return v
}

// callerARN is the principal that creates launch templates: the account root.
func callerARN() string {
	return fmt.Sprintf("arn:aws:iam::%s:root", service.AccountID())
}

// claimedLocked returns what the token of a request was used for. A token used
// for a different request is refused. The caller must hold the lock.
func (m *MemoryStorage) claimedLocked(action string, client ClientRequest) (launchTemplateClaim, bool, error) {
	claim, ok := m.LaunchTemplateClaims[action+"/"+client.Token]
	if client.Token == "" || !ok {
		return launchTemplateClaim{}, false, nil
	}

	if claim.Digest != client.Digest {
		return launchTemplateClaim{}, false, &Error{
			Code:    errCodeIdempotentParameterMismatch,
			Message: "A request with the same client token was made with different parameters.",
		}
	}

	return claim, true, nil
}

// claimLocked records what the token of a request was used for. The caller
// must hold the lock.
func (m *MemoryStorage) claimLocked(action string, client ClientRequest, templateID string, version int64) {
	if client.Token == "" {
		return
	}

	m.LaunchTemplateClaims[action+"/"+client.Token] = launchTemplateClaim{
		Digest:     client.Digest,
		TemplateID: templateID,
		Version:    version,
	}
}

// launchTemplateByNameLocked returns the template of the name, or nil. The
// caller must hold the lock.
func (m *MemoryStorage) launchTemplateByNameLocked(name string) *LaunchTemplate {
	for _, t := range m.LaunchTemplates {
		if t.Name == name {
			return t
		}
	}

	return nil
}

// launchTemplateLocked finds the template a reference names by exactly one of
// its ID and its name. The caller must hold the lock.
func (m *MemoryStorage) launchTemplateLocked(ref LaunchTemplateRef) (*LaunchTemplate, error) {
	switch {
	case ref.ID != "" && ref.Name != "":
		return nil, &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: "Specify either the launch template ID or the launch template name, but not both.",
		}
	case ref.ID != "":
		return m.launchTemplateByIDLocked(ref.ID)
	case ref.Name != "":
		if t := m.launchTemplateByNameLocked(ref.Name); t != nil {
			return t, nil
		}

		return nil, launchTemplateNameNotFound(ref.Name)
	}

	return nil, &Error{
		Code:    errCodeMissingParameter,
		Message: "The request must contain the parameter LaunchTemplateId or LaunchTemplateName",
	}
}

func (m *MemoryStorage) launchTemplateByIDLocked(id string) (*LaunchTemplate, error) {
	if !launchTemplateIDPattern.MatchString(id) {
		return nil, &Error{
			Code:    errCodeLaunchTemplateIDMalformed,
			Message: fmt.Sprintf("Invalid launch template ID: %q", id),
		}
	}

	t, ok := m.LaunchTemplates[id]
	if !ok {
		return nil, &Error{
			Code:    errCodeLaunchTemplateIDNotFound,
			Message: fmt.Sprintf("The specified launch template, with template ID %s, does not exist.", id),
		}
	}

	return t, nil
}

func launchTemplateNameNotFound(name string) error {
	return &Error{
		Code:    errCodeLaunchTemplateNameNotFound,
		Message: fmt.Sprintf("The specified launch template, with template name %s, does not exist.", name),
	}
}

// CreateLaunchTemplate creates a launch template with its first version.
func (m *MemoryStorage) CreateLaunchTemplate(_ context.Context, in *NewLaunchTemplate) (*LaunchTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	claim, ok, err := m.claimedLocked(claimCreateLaunchTemplate, in.Client)
	if err != nil {
		return nil, err
	}

	if t := m.LaunchTemplates[claim.TemplateID]; ok && t != nil {
		return t.clone(), nil
	}

	if m.launchTemplateByNameLocked(in.Name) != nil {
		return nil, &Error{Code: errCodeLaunchTemplateNameExists, Message: "Launch template name already in use."}
	}

	t := &LaunchTemplate{
		ID:             newResourceID(launchTemplateIDPrefix),
		Name:           in.Name,
		CreateTime:     time.Now().UTC(),
		CreatedBy:      callerARN(),
		DefaultVersion: 1,
		Tags:           slices.Clone(in.Tags),
		Versions:       make(map[int64]*LaunchTemplateVersion),
	}
	t.newVersionLocked(in.Description, in.Data)

	m.LaunchTemplates[t.ID] = t
	m.claimLocked(claimCreateLaunchTemplate, in.Client, t.ID, 1)
	m.saveLocked()

	return t.clone(), nil
}

// CreateLaunchTemplateVersion adds a version to a launch template and returns
// both. The default version stays as it is.
func (m *MemoryStorage) CreateLaunchTemplateVersion(_ context.Context, in *NewLaunchTemplateVersion) (*LaunchTemplate, *LaunchTemplateVersion, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	t, err := m.launchTemplateLocked(in.Template)
	if err != nil {
		return nil, nil, err
	}

	claim, ok, err := m.claimedLocked(claimCreateLaunchTemplateVersion, in.Client)
	if err != nil {
		return nil, nil, err
	}

	if v := t.Versions[claim.Version]; ok && claim.TemplateID == t.ID && v != nil {
		return t.clone(), v, nil
	}

	data := in.Data

	if in.SourceVersion != "" {
		source, err := t.versionNumber(in.SourceVersion)
		if err != nil {
			return nil, nil, err
		}

		data = inheritLaunchData(t.Versions[source].Data, in.Data)
	}

	if len(data) == 0 {
		return nil, nil, missingLaunchData()
	}

	// Refused before the version exists, so that a failed request keeps none.
	if err := checkResolveAlias(in.ResolveAlias, data); err != nil {
		return nil, nil, err
	}

	v := t.newVersionLocked(in.Description, data)

	m.claimLocked(claimCreateLaunchTemplateVersion, in.Client, t.ID, v.Number)
	m.saveLocked()

	return t.clone(), v, nil
}

// missingLaunchData is the error for a version with no launch parameter.
func missingLaunchData() error {
	return &Error{Code: errCodeMissingParameter, Message: "The request must contain the parameter " + launchDataParam}
}

// DescribeLaunchTemplates returns the templates of the IDs and names, or every
// template when both are empty, ordered by name.
func (m *MemoryStorage) DescribeLaunchTemplates(_ context.Context, ids, names []string) ([]*LaunchTemplate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	selected := make(map[string]*LaunchTemplate)

	for _, id := range ids {
		t, err := m.launchTemplateByIDLocked(id)
		if err != nil {
			return nil, err
		}

		selected[t.ID] = t
	}

	for _, name := range names {
		t := m.launchTemplateByNameLocked(name)
		if t == nil {
			return nil, launchTemplateNameNotFound(name)
		}

		selected[t.ID] = t
	}

	if len(ids) == 0 && len(names) == 0 {
		selected = m.LaunchTemplates
	}

	out := make([]*LaunchTemplate, 0, len(selected))
	for _, t := range selected {
		out = append(out, t.clone())
	}

	slices.SortFunc(out, func(a, b *LaunchTemplate) int { return strings.Compare(a.Name, b.Name) })

	return out, nil
}

// ModifyLaunchTemplate sets the default version of a launch template; an empty
// version changes nothing.
func (m *MemoryStorage) ModifyLaunchTemplate(_ context.Context, ref LaunchTemplateRef, client ClientRequest) (*LaunchTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	t, err := m.launchTemplateLocked(ref)
	if err != nil {
		return nil, err
	}

	_, claimed, err := m.claimedLocked(claimModifyLaunchTemplate, client)
	if err != nil {
		return nil, err
	}

	if claimed || ref.Version == "" {
		return t.clone(), nil
	}

	n, err := t.versionNumber(ref.Version)
	if err != nil {
		return nil, err
	}

	t.DefaultVersion = n

	m.claimLocked(claimModifyLaunchTemplate, client, t.ID, n)
	m.saveLocked()

	return t.clone(), nil
}

// DeleteLaunchTemplate deletes a launch template with all its versions and
// returns it.
func (m *MemoryStorage) DeleteLaunchTemplate(_ context.Context, ref LaunchTemplateRef) (*LaunchTemplate, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	t, err := m.launchTemplateLocked(ref)
	if err != nil {
		return nil, err
	}

	delete(m.LaunchTemplates, t.ID)
	m.saveLocked()

	return t.clone(), nil
}

// ResolvedLaunchTemplate is the version of a launch template a reference
// resolves to.
type ResolvedLaunchTemplate struct {
	ID      string
	Name    string
	Version int64
	// Data are the LaunchTemplateData.* parameters of the version, without
	// that prefix.
	Data url.Values
}

// ResolveLaunchTemplate finds a launch template by ID or name and the version
// the reference asks for, which is the default one when it names none.
func (m *MemoryStorage) ResolveLaunchTemplate(_ context.Context, ref LaunchTemplateRef) (*ResolvedLaunchTemplate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	t, err := m.launchTemplateLocked(ref)
	if err != nil {
		return nil, err
	}

	n, err := t.versionNumber(ref.Version)
	if err != nil {
		return nil, err
	}

	return &ResolvedLaunchTemplate{ID: t.ID, Name: t.Name, Version: n, Data: maps.Clone(t.Versions[n].Data)}, nil
}

// DeleteLaunchTemplateVersions deletes versions of a launch template and
// reports which numbers it held and which it did not. A request naming the
// default version deletes nothing.
func (m *MemoryStorage) DeleteLaunchTemplateVersions(_ context.Context, ref LaunchTemplateRef, numbers []int64) (t *LaunchTemplate, deleted, missing []int64, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	held, err := m.launchTemplateLocked(ref)
	if err != nil {
		return nil, nil, nil, err
	}

	if slices.Contains(numbers, held.DefaultVersion) {
		return nil, nil, nil, &Error{
			Code:    errInvalidParameter,
			Message: "The default version of a launch template cannot be deleted.",
		}
	}

	for _, n := range numbers {
		if _, ok := held.Versions[n]; !ok {
			missing = append(missing, n)

			continue
		}

		delete(held.Versions, n)
		deleted = append(deleted, n)
	}

	m.saveLocked()

	return held.clone(), deleted, missing, nil
}
