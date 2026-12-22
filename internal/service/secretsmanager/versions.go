package secretsmanager

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	// maxStageLabels is the number of staging labels the versions of one secret
	// can carry between them.
	maxStageLabels = 20
	// maxStageLength is the longest staging label.
	maxStageLength = 256
)

const (
	// maxVersionsPerSecret is the number of versions above which Secrets
	// Manager removes deprecated ones.
	maxVersionsPerSecret = 100
	// versionRetention is how long a version is kept whatever the count.
	versionRetention = 24 * time.Hour
)

// compareByCreation orders versions from oldest to newest.
func compareByCreation(a, b *SecretVersion) int {
	if c := a.CreatedDate.Compare(b.CreatedDate); c != 0 {
		return c
	}

	return strings.Compare(a.VersionID, b.VersionID)
}

// pruneVersions removes the oldest deprecated versions, those without a staging
// label, while the secret holds more than 100 versions. Versions created less
// than 24 hours ago are kept, so the count can stay above 100.
func (s *Secret) pruneVersions(now time.Time) {
	excess := len(s.VersionIDs) - maxVersionsPerSecret
	if excess <= 0 {
		return
	}

	cutoff := now.Add(-versionRetention)

	var removable []*SecretVersion

	for _, v := range s.VersionIDs {
		if len(v.VersionStages) == 0 && v.CreatedDate.Before(cutoff) {
			removable = append(removable, v)
		}
	}

	slices.SortFunc(removable, compareByCreation)

	for _, v := range removable[:min(excess, len(removable))] {
		delete(s.VersionIDs, v.VersionID)
	}
}

// hasValue reports whether the version holds a secret value. Secret values
// cannot be empty in AWS, so an empty version is a rotation placeholder.
func (v *SecretVersion) hasValue() bool {
	return v.SecretString != "" || len(v.SecretBinary) > 0
}

// sameValue reports whether the version holds exactly this value.
func (v *SecretVersion) sameValue(secretString string, secretBinary []byte) bool {
	return v.SecretString == secretString && bytes.Equal(v.SecretBinary, secretBinary)
}

// clone returns a copy of the version whose staging labels are sorted.
func (v *SecretVersion) clone() *SecretVersion {
	c := *v
	c.SecretBinary = slices.Clone(v.SecretBinary)
	c.VersionStages = slices.Sorted(slices.Values(v.VersionStages))

	if v.LastAccessedDate != nil {
		accessed := *v.LastAccessedDate
		c.LastAccessedDate = &accessed
	}

	return &c
}

// clone returns a deep copy of the secret, so callers can read it after the
// storage lock is released.
func (s *Secret) clone() *Secret {
	c := *s
	c.Tags = slices.Clone(s.Tags)
	c.ReplicationStatus = slices.Clone(s.ReplicationStatus)
	c.ExternalSecretRotationMetadata = slices.Clone(s.ExternalSecretRotationMetadata)
	c.LastAccessedDate = cloneTime(s.LastAccessedDate)
	c.DeletedDate = cloneTime(s.DeletedDate)
	c.NextRotationDate = cloneTime(s.NextRotationDate)
	c.LastRotationDate = cloneTime(s.LastRotationDate)
	c.LastScheduledRotation = cloneTime(s.LastScheduledRotation)
	c.ScheduledDeletionDate = cloneTime(s.ScheduledDeletionDate)

	if s.RotationRules != nil {
		rules := *s.RotationRules
		c.RotationRules = &rules
	}

	c.VersionIDs = make(map[string]*SecretVersion, len(s.VersionIDs))
	for id, v := range s.VersionIDs {
		c.VersionIDs[id] = v.clone()
	}

	return &c
}

// versionStages returns the version-to-labels map of every version that has at
// least one label, the shape DescribeSecret and ListSecrets report.
func (s *Secret) versionStages() map[string][]string {
	stages := make(map[string][]string, len(s.VersionIDs))

	for id, v := range s.VersionIDs {
		if len(v.VersionStages) > 0 {
			stages[id] = slices.Sorted(slices.Values(v.VersionStages))
		}
	}

	return stages
}

// versionWithStage returns the version that carries the label, or nil.
func (s *Secret) versionWithStage(stage string) *SecretVersion {
	for _, id := range slices.Sorted(maps.Keys(s.VersionIDs)) {
		if v := s.VersionIDs[id]; slices.Contains(v.VersionStages, stage) {
			return v
		}
	}

	return nil
}

// currentVersionID returns the ID of the AWSCURRENT version, or "".
func (s *Secret) currentVersionID() string {
	if v := s.versionWithStage(stageCurrent); v != nil {
		return v.VersionID
	}

	return ""
}

// readVersion selects the version GetSecretValue returns: the AWSCURRENT
// version unless a version ID or staging label says otherwise.
func (s *Secret) readVersion(versionID, versionStage string) (*SecretVersion, error) {
	if versionID == "" && versionStage == "" {
		versionStage = stageCurrent
	}

	var version *SecretVersion

	if versionID != "" {
		version = s.VersionIDs[versionID]
		if version == nil {
			return nil, newError(errResourceNotFound,
				"Secrets Manager can't find the specified secret value for VersionId: %s", versionID)
		}

		if versionStage != "" && !slices.Contains(version.VersionStages, versionStage) {
			return nil, newError(errResourceNotFound,
				"You provided a VersionStage that is not associated to the provided VersionId.")
		}
	} else {
		version = s.versionWithStage(versionStage)
		if version == nil {
			return nil, newError(errResourceNotFound,
				"Secrets Manager can't find the specified secret value for staging label: %s", versionStage)
		}
	}

	if !version.hasValue() {
		return nil, newError(errResourceNotFound,
			"Secrets Manager can't find the specified secret value for VersionId: %s", version.VersionID)
	}

	return version, nil
}

// attachStage adds a staging label to a version. A label lives on one version
// at a time, so it is taken from its previous holder; when that label is
// AWSCURRENT, the previous holder receives AWSPREVIOUS in return.
func (s *Secret) attachStage(versionID, stage string) error {
	if stage == "" || len(stage) > maxStageLength {
		return newError(errInvalidParameter, "VersionStage must be between 1 and %d characters.", maxStageLength)
	}

	target := s.VersionIDs[versionID]
	if target == nil {
		return newError(errResourceNotFound, "Secrets Manager can't find the specified secret version: %s", versionID)
	}

	if slices.Contains(target.VersionStages, stage) {
		return nil
	}

	previousHolder := s.versionWithStage(stage)

	// Checked before anything moves, so that a refused call changes nothing.
	if added := s.labelsAdded(stage, previousHolder); added > 0 && s.labelCount()+added > maxStageLabels {
		return newError(errLimitExceeded,
			"The request failed because a secret can have at most %d staging labels across its versions.", maxStageLabels)
	}

	if previousHolder != nil {
		previousHolder.VersionStages = slices.DeleteFunc(previousHolder.VersionStages, func(l string) bool { return l == stage })
	}

	target.VersionStages = append(target.VersionStages, stage)

	if stage == stageCurrent && previousHolder != nil {
		return s.attachStage(previousHolder.VersionID, stagePrevious)
	}

	return nil
}

// labelCount returns the number of staging labels across all versions.
func (s *Secret) labelCount() int {
	count := 0
	for _, v := range s.VersionIDs {
		count += len(v.VersionStages)
	}

	return count
}

// labelsAdded returns by how many labels attaching stage would grow the secret:
// moving a label adds none, except that moving AWSCURRENT may create
// AWSPREVIOUS.
func (s *Secret) labelsAdded(stage string, holder *SecretVersion) int {
	if holder == nil {
		return 1
	}

	if stage == stageCurrent && s.versionWithStage(stagePrevious) == nil {
		return 1
	}

	return 0
}

// cloneTime returns a copy of an optional time.
func cloneTime(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}

	c := *t

	return &c
}
