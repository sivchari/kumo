package lambda

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// primaryOnly is the draw that keeps a weighted alias on its own version.
const primaryOnly = 1.0

// releases is what a function name has published. It outlives the function:
// Lambda never reuses a version number, even after the function is deleted and
// created again.
type releases struct {
	LastVersion int
	// LastSource identifies $LATEST as it was when LastVersion was published.
	LastSource string
	Versions   map[string]*Function
	Aliases    map[string]*functionAlias
}

// ResolveFunction returns the configuration a FunctionName addresses: $LATEST,
// a published version or the version behind an alias. A qualified name gives a
// qualified FunctionArn, and Version is the version holding the
// configuration. draw, in [0,1), picks among the versions of a weighted alias.
func (s *MemoryStorage) ResolveFunction(_ context.Context, functionName string, draw float64) (*Function, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	fn, ok := s.resolveLocked(functionName, draw)
	if !ok {
		return nil, s.notFoundLocked(functionName)
	}

	return fn, nil
}

// resolveLocked is ResolveFunction for a caller holding s.mu. The result is a
// copy.
func (s *MemoryStorage) resolveLocked(functionName string, draw float64) (*Function, bool) {
	fn, qualifier, ok := s.addressLocked(functionName)
	if !ok {
		return nil, false
	}

	if qualifier == "" {
		return fn.clone(), true
	}

	target, ok := s.qualifiedLocked(fn, qualifier, draw)
	if !ok {
		return nil, false
	}

	out := target.clone()
	out.FunctionArn = fn.FunctionArn + ":" + qualifier
	// kumo runs no code: whatever serves the function serves its versions.
	out.InvokeEndpoint = fn.InvokeEndpoint

	return out, true
}

// qualifiedLocked returns the stored configuration a qualifier of fn names: a
// version, or the one of its versions an alias picks with draw.
func (s *MemoryStorage) qualifiedLocked(fn *Function, qualifier string, draw float64) (*Function, bool) {
	if alias := s.aliasLocked(fn.FunctionName, qualifier); alias != nil {
		qualifier = alias.versionFor(draw)
	}

	return s.versionLocked(fn, qualifier)
}

// versionLocked returns the stored configuration of $LATEST or of a published
// version of fn.
func (s *MemoryStorage) versionLocked(fn *Function, version string) (*Function, bool) {
	if version == latestVersion {
		return fn, true
	}

	rel, ok := s.Releases[fn.FunctionName]
	if !ok {
		return nil, false
	}

	published, ok := rel.Versions[version]

	return published, ok
}

// releasesLocked returns what a function has published, adding the record when
// there is none. The caller must hold s.mu for writing.
func (s *MemoryStorage) releasesLocked(functionName string) *releases {
	rel, ok := s.Releases[functionName]
	if !ok {
		rel = &releases{}
		s.Releases[functionName] = rel
	}

	return rel
}

// notFoundLocked is the error for a FunctionName that addresses nothing. The
// caller must hold s.mu.
func (s *MemoryStorage) notFoundLocked(functionName string) error {
	target := functionName

	if fn, qualifier, ok := s.addressLocked(functionName); ok && qualifier != "" {
		target = fn.FunctionArn + ":" + qualifier
	}

	return &FunctionError{Type: ErrResourceNotFound, Message: "Function not found: " + target}
}

// PublishVersion publishes $LATEST as the next version, or returns the last
// version when nothing changed since it was published.
func (s *MemoryStorage) PublishVersion(_ context.Context, functionName string, req *PublishVersionRequest) (*Function, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return nil, s.notFoundLocked(functionName)
	}

	if err := req.check(fn); err != nil {
		return nil, err
	}

	version := s.publishLocked(fn, req.Description)

	s.saveLocked()

	return version.clone(), nil
}

// check refuses to publish a $LATEST other than the one the request expects,
// or to publish it anywhere but as a numbered version.
func (req *PublishVersionRequest) check(fn *Function) error {
	if err := checkPublishTo(req.PublishTo); err != nil {
		return err
	}

	if err := checkRevision(fn.RevisionID, req.RevisionID, readFunction); err != nil {
		return err
	}

	if err := checkDescription(req.Description); err != nil {
		return err
	}

	if req.CodeSha256 != "" && req.CodeSha256 != fn.CodeSha256 {
		return &FunctionError{
			Type: ErrInvalidParameterValue,
			Message: fmt.Sprintf("CodeSHA256 (%s) is different from current CodeSHA256 in $LATEST (%s). "+
				"Please try again with the CodeSHA256 in $LATEST.", req.CodeSha256, fn.CodeSha256),
		}
	}

	return nil
}

// checkPublishTo refuses any PublishTo: its one value publishes to
// $LATEST.PUBLISHED, which kumo does not have.
func checkPublishTo(publishTo string) error {
	if publishTo == "" {
		return nil
	}

	return &FunctionError{Type: ErrInvalidParameterValue, Message: "PublishTo is not supported: " + publishTo}
}

// The calls a caller reads the current RevisionId with.
const (
	readFunction = "GetFunction/GetAlias"
	readPolicy   = "GetPolicy"
)

// checkRevision refuses a change made against a revision that is no longer the
// current one, naming the call that reads it. An empty revisionID accepts any.
func checkRevision(current, revisionID, read string) error {
	if revisionID == "" || revisionID == current {
		return nil
	}

	return &FunctionError{
		Type: ErrPreconditionFailed,
		Message: "The Revision Id provided does not match the latest Revision Id. " +
			"Call the " + read + " API to retrieve the latest Revision Id",
	}
}

// publishLocked returns the stored version that holds $LATEST, adding it when
// there is none. The caller must hold s.mu for writing.
func (s *MemoryStorage) publishLocked(fn *Function, description string) *Function {
	rel := s.releasesLocked(fn.FunctionName)
	source := releaseSource(fn)

	if last, ok := rel.Versions[strconv.Itoa(rel.LastVersion)]; ok && rel.LastSource == source {
		return last
	}

	rel.LastVersion++
	rel.LastSource = source

	version := fn.clone()
	version.Version = strconv.Itoa(rel.LastVersion)
	version.FunctionArn = fn.FunctionArn + ":" + version.Version
	version.RevisionID = uuid.NewString()
	version.Tags, version.Policy, version.InvokeEndpoint = nil, nil, ""

	if description != "" {
		version.Description = description
	}

	if rel.Versions == nil {
		rel.Versions = make(map[string]*Function)
	}

	rel.Versions[version.Version] = version

	return version
}

// releaseSource fingerprints the code and configuration a version of fn would
// hold. It leaves out only what does not make a new version.
func releaseSource(fn *Function) string {
	content := fn.clone()
	content.FunctionArn, content.Version, content.RevisionID = "", "", ""
	content.LastModified = time.Time{}
	content.State, content.StateReason, content.StateReasonCode, content.LastUpdateStatus = "", "", "", ""
	content.Tags, content.Policy, content.InvokeEndpoint = nil, nil, ""

	if content.Code != nil {
		content.Code.ZipFile = nil // CodeSha256 stands for it.
	}

	// A Function holds nothing that fails to marshal.
	data, _ := json.Marshal(content)
	sum := sha256.Sum256(data)

	return base64.StdEncoding.EncodeToString(sum[:])
}

// ListVersionsByFunction returns $LATEST and every published version, in no
// particular order.
func (s *MemoryStorage) ListVersionsByFunction(_ context.Context, functionName string) ([]*Function, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	addressed, ok := s.resolveLocked(functionName, primaryOnly)
	if !ok {
		return nil, s.notFoundLocked(functionName)
	}

	latest := s.Functions[addressed.FunctionName].clone()
	latest.FunctionArn += ":" + latestVersion
	versions := []*Function{latest}

	if rel, ok := s.Releases[latest.FunctionName]; ok {
		for _, version := range rel.Versions {
			versions = append(versions, version.clone())
		}
	}

	return versions, nil
}

// DeleteVersion deletes a published version of a function, unless an alias
// references it. Deleting one that does not exist succeeds.
func (s *MemoryStorage) DeleteVersion(_ context.Context, functionName, version string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	fn, ok := s.lookupLocked(functionName)
	if !ok {
		return s.notFoundLocked(functionName)
	}

	if aliases := s.referencingAliasesLocked(fn.FunctionName, version); len(aliases) > 0 {
		return versionInUse(version, aliases)
	}

	if rel, ok := s.Releases[fn.FunctionName]; ok {
		delete(rel.Versions, version)
		delete(s.EventInvokeConfigs, fn.FunctionName+":"+version)
		s.saveLocked()
	}

	return nil
}

// retireReleasesLocked drops everything a deleted function published but the
// last version number. The caller must hold s.mu for writing.
func (s *MemoryStorage) retireReleasesLocked(functionName string) {
	if rel, ok := s.Releases[functionName]; ok {
		s.Releases[functionName] = &releases{LastVersion: rel.LastVersion}
	}
}

// splitQualifiedName returns a FunctionName without its qualifier, and the
// qualifier.
func splitQualifiedName(functionName string) (string, string) {
	qualifier := qualifierInName(functionName)
	if qualifier == "" {
		return functionName, ""
	}

	return strings.TrimSuffix(functionName, ":"+qualifier), qualifier
}
