package secretsmanager

import (
	"context"
	"slices"

	"github.com/google/uuid"
)

// RotationRun describes a rotation that RotateSecret has configured and that
// the caller must now execute.
type RotationRun struct {
	// SecretARN identifies the secret for the follow-up storage calls.
	SecretARN string
	// Token is the ClientRequestToken, which is also the VersionId of the new
	// version.
	Token string
	// LambdaARN is the rotation function to invoke.
	LambdaARN string
	// Immediate is true for a full rotation and false when RotateImmediately was
	// off, in which case only the testSecret step runs.
	Immediate bool
	// Secret is a snapshot taken after the configuration was applied.
	Secret *Secret
}

// RotateSecret configures rotation and creates the AWSPENDING version that the
// rotation function fills in.
//
// A second rotation is refused while an AWSPENDING version other than the
// requested token is outstanding, because the previous rotation is then
// presumed still in progress.
func (m *MemoryStorage) RotateSecret(_ context.Context, req *RotateSecretRequest) (*RotationRun, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(req.SecretID)
	if secret == nil {
		return nil, secretNotFoundError(req.SecretID)
	}

	if secret.DeletedDate != nil {
		return nil, errScheduledForDeletion()
	}

	lambdaARN := req.RotationLambdaARN
	if lambdaARN == "" {
		lambdaARN = secret.RotationLambdaARN
	}

	if lambdaARN == "" {
		return nil, newError(errInvalidRequest,
			"No Lambda rotation function ARN is associated with this secret.")
	}

	token, err := m.rotationToken(secret, req.ClientRequestToken)
	if err != nil {
		return nil, err
	}

	now := m.now()
	immediate := req.RotateImmediately == nil || *req.RotateImmediately

	if err := m.preparePendingVersion(secret, token, immediate); err != nil {
		return nil, err
	}

	if req.RotationRules != nil {
		rules := *req.RotationRules
		secret.RotationRules = &rules
	}

	secret.RotationEnabled = true
	secret.RotationLambdaARN = lambdaARN
	secret.NextRotationDate = nextRotation(secret.RotationRules, now)
	secret.LastChangedDate = now

	m.saveLocked()

	return &RotationRun{
		SecretARN: secret.ARN,
		Token:     token,
		LambdaARN: lambdaARN,
		Immediate: immediate,
		Secret:    secret.clone(),
	}, nil
}

// rotationToken picks the version ID of the rotation: the requested token, or a
// new one. It fails while another rotation's AWSPENDING version is outstanding.
func (m *MemoryStorage) rotationToken(secret *Secret, requested string) (string, error) {
	pending := secret.versionWithStage(stagePending)
	if pending != nil && pending.VersionID != secret.currentVersionID() {
		if requested != "" && requested != pending.VersionID {
			return "", newError(errInvalidRequest,
				"A previous rotation isn't complete. That rotation will be reattempted.")
		}

		// Retry of the outstanding rotation.
		return pending.VersionID, nil
	}

	if requested == "" {
		return uuid.New().String(), nil
	}

	if _, exists := secret.VersionIDs[requested]; exists {
		return "", newError(errInvalidRequest,
			"ClientRequestToken %s already identifies a version of this secret.", requested)
	}

	return requested, nil
}

// preparePendingVersion makes sure the rotation's version exists and carries
// AWSPENDING. A configuration test (immediate false) runs testSecret against
// AWSPENDING, so that version starts as a copy of the current value; a real
// rotation starts empty and the createSecret step fills it in.
func (m *MemoryStorage) preparePendingVersion(secret *Secret, token string, immediate bool) error {
	if secret.VersionIDs[token] == nil {
		version := &SecretVersion{VersionID: token, CreatedDate: m.now(), KmsKeyID: secret.KmsKeyID}

		if current := secret.versionWithStage(stageCurrent); !immediate && current != nil {
			version.SecretString = current.SecretString
			version.SecretBinary = current.SecretBinary
		}

		secret.VersionIDs[token] = version
	}

	return secret.attachStage(token, stagePending)
}

// CompleteRotation records a successful rotation: LastRotatedDate becomes now
// and the next rotation is scheduled from now.
func (m *MemoryStorage) CompleteRotation(_ context.Context, secretID, _ string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil || !secret.RotationEnabled {
		// Deleted or cancelled while the rotation ran.
		return nil
	}

	now := m.now()
	secret.LastRotationDate = &now
	secret.NextRotationDate = nextRotation(secret.RotationRules, now)
	secret.LastChangedDate = now

	m.saveLocked()

	return nil
}

// DiscardRotationVersion removes the AWSPENDING label from the rotation's
// version and drops the version once it carries no label. It ends a
// configuration test, which leaves nothing behind.
func (m *MemoryStorage) DiscardRotationVersion(_ context.Context, secretID, token string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil
	}

	version := secret.VersionIDs[token]
	if version == nil {
		return nil
	}

	version.VersionStages = slices.DeleteFunc(version.VersionStages, func(l string) bool { return l == stagePending })

	if len(version.VersionStages) == 0 {
		delete(secret.VersionIDs, token)
	}

	m.saveLocked()

	return nil
}

// CancelRotateSecret turns automatic rotation off. It returns the AWSPENDING
// version, if any, which the caller should evaluate for cleanup as AWS advises.
func (m *MemoryStorage) CancelRotateSecret(_ context.Context, secretID string) (*Secret, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	secret := m.findSecret(secretID)
	if secret == nil {
		return nil, "", secretNotFoundError(secretID)
	}

	if secret.DeletedDate != nil {
		return nil, "", errScheduledForDeletion()
	}

	secret.RotationEnabled = false
	secret.NextRotationDate = nil
	secret.LastChangedDate = m.now()

	var pendingID string
	if pending := secret.versionWithStage(stagePending); pending != nil {
		pendingID = pending.VersionID
	}

	m.saveLocked()

	return secret.clone(), pendingID, nil
}
