package kms

import (
	"net/http"
	"time"
)

// includeKeyMaterialValues is the IncludeKeyMaterial enum of ListKeyRotations.
var includeKeyMaterialValues = []string{includeAllKeyMaterial, includeRotationsOnly}

// RotateKeyOnDemand handles the RotateKeyOnDemand API.
func (s *Service) RotateKeyOnDemand(w http.ResponseWriter, r *http.Request) {
	var req RotateKeyOnDemandRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	key, err := s.storage.RotateKeyOnDemand(r.Context(), req.KeyID)
	if err != nil {
		handleKMSError(w, err)

		return
	}

	writeKMSResponse(w, &RotateKeyOnDemandResponse{KeyID: key.Arn})
}

// ListKeyRotations handles the ListKeyRotations API.
func (s *Service) ListKeyRotations(w http.ResponseWriter, r *http.Request) {
	var req ListKeyRotationsRequest
	if !decodeKMSRequest(w, r, &req) || !requireKMSKeyID(w, nil, req.KeyID) {
		return
	}

	if req.IncludeKeyMaterial != "" && !requireEnum(w, "includeKeyMaterial", req.IncludeKeyMaterial, includeKeyMaterialValues) {
		return
	}

	if !validatePaging(w, req.Limit, req.Marker, maxGrantPageSize) {
		return
	}

	limit := 0
	if req.Limit != nil {
		limit = int(*req.Limit)
	}

	entries, nextMarker, err := s.storage.ListKeyRotations(r.Context(), req.KeyID, req.IncludeKeyMaterial == includeAllKeyMaterial, limit, deref(req.Marker))
	if err != nil {
		handleKMSError(w, err)

		return
	}

	resp := &ListKeyRotationsResponse{
		Rotations:  make([]RotationsListEntry, 0, len(entries)),
		NextMarker: nextMarker,
		Truncated:  nextMarker != "",
	}

	for i := range entries {
		e := &entries[i]

		resp.Rotations = append(resp.Rotations, RotationsListEntry{
			KeyID:                  e.KeyID,
			KeyMaterialID:          e.KeyMaterialID,
			KeyMaterialState:       e.State,
			ImportState:            e.ImportState,
			ExpirationModel:        e.ExpirationModel,
			ValidTo:                optionalEpochSeconds(e.ValidTo),
			KeyMaterialDescription: e.Description,
			RotationDate:           optionalEpochSeconds(e.RotationDate),
			RotationType:           e.RotationType,
		})
	}

	writeKMSResponse(w, resp)
}

// optionalEpochSeconds converts t to epoch seconds, or nil for a missing time.
func optionalEpochSeconds(t *time.Time) *float64 {
	if t == nil {
		return nil
	}

	seconds := epochSeconds(*t)

	return &seconds
}
