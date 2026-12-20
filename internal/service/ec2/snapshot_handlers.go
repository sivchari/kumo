package ec2

import (
	"net/http"

	"github.com/google/uuid"
)

// minSnapshotsMaxResults is the smallest MaxResults of DescribeSnapshots (EC2
// API reference).
const minSnapshotsMaxResults = 5

// CreateSnapshot handles the CreateSnapshot action. Honoured: VolumeId,
// Description and TagSpecification.N for the snapshot resource type. Location,
// OutpostArn and DryRun are not supported.
func (s *Service) CreateSnapshot(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	volumeID := r.Form.Get("VolumeId")
	if !requireEC2Parameter(w, volumeID == "", "VolumeId") {
		return
	}

	snap, err := s.storage.CreateSnapshot(r.Context(), &CreateSnapshotRequest{
		VolumeID:    volumeID,
		Description: r.Form.Get("Description"),
		Tags:        parseTagSpecificationsForResourceType(r.Form, "snapshot"),
	})
	if err != nil {
		handleError(w, err)

		return
	}

	// AWS returns the snapshot in the pending state; it is complete by the
	// time anything can describe it.
	xmlSnap := convertToXMLSnapshot(snap)
	xmlSnap.Status = snapshotStatePending
	xmlSnap.Progress = snapshotProgressPending
	xmlSnap.RequestID = uuid.New().String()

	writeEC2XMLResponse(w, XMLCreateSnapshotResponse{Xmlns: ec2XMLNS, XMLSnapshot: xmlSnap})
}

// DeleteSnapshot handles the DeleteSnapshot action. DryRun is not supported.
func (s *Service) DeleteSnapshot(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("SnapshotId")
	if !requireEC2Parameter(w, id == "", "SnapshotId") {
		return
	}

	if err := s.storage.DeleteSnapshot(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteSnapshotResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// DescribeSnapshots handles the DescribeSnapshots action. Honoured:
// SnapshotId.N, Owner.N, RestorableBy.N, MaxResults, NextToken and the
// snapshot-id, volume-id, status, owner-id, owner-alias, description,
// volume-size, encrypted, progress, start-time, storage-tier, tag:<key>,
// tag-key and tag-value filters. DryRun is not supported.
func (s *Service) DescribeSnapshots(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	req := &DescribeSnapshotsRequest{
		SnapshotIDs:  parseIndexedListFromForm(r.Form, "SnapshotId"),
		Owners:       parseIndexedListFromForm(r.Form, "Owner"),
		RestorableBy: parseIndexedListFromForm(r.Form, "RestorableBy"),
	}

	page, err := parsePageRequest(r.Form, minSnapshotsMaxResults, maxPageResults)
	if err != nil {
		handleError(w, err)

		return
	}

	if len(req.SnapshotIDs) > 0 && page.MaxResults > 0 {
		writeError(w, errCodeInvalidParameterCombination,
			"The parameter snapshotSet cannot be used with the parameter maxResults", http.StatusBadRequest)

		return
	}

	snaps, err := s.storage.DescribeSnapshots(r.Context(), req)
	if err != nil {
		handleError(w, err)

		return
	}

	snaps, err = filterSnapshots(snaps, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	snaps, next, err := paginate(snaps, func(sn *Snapshot) string { return sn.SnapshotID }, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLSnapshotItem, 0, len(snaps))
	for _, sn := range snaps {
		items = append(items, XMLSnapshotItem{XMLSnapshot: convertToXMLSnapshot(sn)})
	}

	writeEC2XMLResponse(w, XMLDescribeSnapshotsResponse{
		Xmlns:       ec2XMLNS,
		RequestID:   uuid.New().String(),
		SnapshotSet: XMLSnapshotSet{Items: items},
		NextToken:   next,
	})
}

// convertToXMLSnapshot converts a Snapshot to its wire form.
func convertToXMLSnapshot(s *Snapshot) XMLSnapshot {
	return XMLSnapshot{
		SnapshotID:  s.SnapshotID,
		VolumeID:    s.VolumeID,
		Status:      s.State,
		StartTime:   formatEC2Time(s.StartTime),
		Progress:    snapshotProgressCompleted,
		OwnerID:     s.OwnerID,
		Description: s.Description,
		VolumeSize:  s.VolumeSize,
		Encrypted:   s.Encrypted,
		KmsKeyID:    s.KmsKeyID,
		TagSet:      convertToXMLTagSet(s.Tags),
		StorageTier: storageTierStandard,
	}
}
