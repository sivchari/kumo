package ec2

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

const errCodeLaunchParameterMismatch = "IdempotentParameterMismatch"

// launchDigest identifies the parameters of a launch, to tell a retry with the
// same client token from a different request.
func launchDigest(req *RunInstancesRequest) (string, error) {
	// Launch is not part of the request's own JSON form.
	raw, err := json.Marshal(struct {
		Request *RunInstancesRequest
		Launch  LaunchSettings
	}{req, req.Launch})
	if err != nil {
		return "", fmt.Errorf("failed to encode launch parameters: %w", err)
	}

	sum := sha256.Sum256(raw)

	return hex.EncodeToString(sum[:]), nil
}

// earlierLaunchLocked returns the instances and the reservation ID of the
// launch that used the request's client token, or no instances when none did,
// together with the digest of the request. A token used with other parameters
// is an error. The caller must hold the lock.
func (m *MemoryStorage) earlierLaunchLocked(req *RunInstancesRequest) ([]*Instance, string, string, error) {
	digest, err := launchDigest(req)
	if err != nil || req.Launch.ClientToken == "" {
		return nil, "", digest, err
	}

	for id, reservation := range m.Reservations {
		var launched []*Instance

		for _, member := range reservation.Instances {
			inst, ok := m.Instances[member.InstanceID]
			if !ok || inst.ClientToken != req.Launch.ClientToken {
				continue
			}

			if inst.LaunchDigest != digest {
				return nil, "", "", &Error{
					Code:    errCodeLaunchParameterMismatch,
					Message: "A request with the same client token was made with different parameters.",
				}
			}

			launched = append(launched, m.instanceViewLocked(inst))
		}

		if len(launched) > 0 {
			return launched, id, digest, nil
		}
	}

	return nil, "", digest, nil
}
