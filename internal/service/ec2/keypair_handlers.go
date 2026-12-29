package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// CreateKeyPair handles the CreateKeyPair action.
func (s *Service) CreateKeyPair(w http.ResponseWriter, r *http.Request) {
	var req CreateKeyPairRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.KeyName == "", "KeyName") {
		return
	}

	kp, err := s.storage.CreateKeyPair(r.Context(), req.KeyName, req.KeyType)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := XMLCreateKeyPairResponse{
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyMaterial:    kp.KeyMaterial,
		KeyPairID:      kp.KeyPairID,
	}

	tags, ok := s.tagCreated(w, r, kp.KeyPairID, resourceTypeKeyPair)
	if !ok {
		return
	}

	if len(tags) > 0 {
		set := convertToXMLTagSet(tags)
		resp.TagSet = &set
	}

	writeEC2XMLResponse(w, resp)
}

// DeleteKeyPair handles the DeleteKeyPair action.
func (s *Service) DeleteKeyPair(w http.ResponseWriter, r *http.Request) {
	var req DeleteKeyPairRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, req.KeyName == "" && req.KeyPairID == "", "KeyName or KeyPairId") {
		return
	}

	err := s.storage.DeleteKeyPair(r.Context(), req.KeyName, req.KeyPairID)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteKeyPairResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		Return:    true,
	})
}

// DescribeKeyPairs handles the DescribeKeyPairs action. It honours KeyName.N,
// KeyPairId.N, IncludePublicKey and Filter.N.
func (s *Service) DescribeKeyPairs(w http.ResponseWriter, r *http.Request) {
	var req DescribeKeyPairsRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	keyPairs, err := s.storage.DescribeKeyPairs(r.Context(), req.KeyNames, req.KeyPairIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	keyPairs, err = keyPairFilters.apply(keyPairs, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	xmlKeyPairs := make([]XMLKeyPairInfo, 0, len(keyPairs))
	for _, kp := range keyPairs {
		xmlKeyPairs = append(xmlKeyPairs, convertToXMLKeyPairInfo(kp, req.IncludePublicKey))
	}

	writeEC2XMLResponse(w, XMLDescribeKeyPairsResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		KeySet:    XMLKeyPairSet{Items: xmlKeyPairs},
	})
}

// convertToXMLKeyPairInfo converts a key pair to its wire form. The public key
// is reported only when the request asked for it, as AWS does.
func convertToXMLKeyPairInfo(kp *KeyPair, includePublicKey bool) XMLKeyPairInfo {
	info := XMLKeyPairInfo{
		KeyName:        kp.KeyName,
		KeyFingerprint: kp.KeyFingerprint,
		KeyPairID:      kp.KeyPairID,
		KeyType:        kp.KeyType,
	}

	if !kp.CreateTime.IsZero() {
		info.CreateTime = formatEC2Time(kp.CreateTime)
	}

	if includePublicKey {
		info.PublicKey = kp.PublicKey
	}

	if len(kp.Tags) > 0 {
		set := convertToXMLTagSet(kp.Tags)
		info.TagSet = &set
	}

	return info
}
