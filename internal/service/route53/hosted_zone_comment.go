package route53

import (
	"net/http"
	"unicode/utf8"
)

// maxCommentLength is the documented limit of a hosted zone comment.
const maxCommentLength = 256

// UpdateHostedZoneComment handles the UpdateHostedZoneComment API.
func (s *Service) UpdateHostedZoneComment(w http.ResponseWriter, r *http.Request) {
	var req UpdateHostedZoneCommentRequest
	if !readXMLBody(w, r, &req) {
		return
	}

	if utf8.RuneCountInString(req.Comment) > maxCommentLength {
		writeErrorResponse(w, http.StatusBadRequest, "InvalidInput", "The comment is longer than 256 characters.")

		return
	}

	zone, err := s.storage.UpdateHostedZoneComment("/hostedzone/"+r.PathValue("id"), req.Comment)
	if err != nil {
		writeZoneError(w, err)

		return
	}

	writeXMLResponse(w, http.StatusOK, UpdateHostedZoneCommentResponse{XMLNS: xmlns, HostedZone: *zone})
}

// UpdateHostedZoneComment replaces the comment of a hosted zone and returns the
// zone. An empty comment deletes it.
func (s *MemoryStorage) UpdateHostedZoneComment(id, comment string) (*HostedZone, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	zone, exists := s.HostedZones[id]
	if !exists {
		return nil, ErrHostedZoneNotFound
	}

	zone.Config.Comment = comment

	s.saveLocked()

	return zone.clone(), nil
}
