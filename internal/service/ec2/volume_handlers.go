package ec2

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
)

// Page size bounds of DescribeVolumes (EC2 API reference).
const (
	minVolumesMaxResults = 5
	maxVolumesMaxResults = 500
)

// setFormInt stores the integer parameter in dst, leaving it nil when the form
// does not carry the parameter.
func setFormInt(form url.Values, key string, dst **int) error {
	raw := form.Get(key)
	if raw == "" {
		return nil
	}

	n, err := strconv.Atoi(raw)
	if err != nil {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Value (%s) for parameter %s is invalid.", raw, key),
		}
	}

	*dst = &n

	return nil
}

// parseCreateVolumeRequest reads the CreateVolume parameters kumo honours.
func parseCreateVolumeRequest(form url.Values) (*CreateVolumeRequest, error) {
	req := &CreateVolumeRequest{
		AvailabilityZone:   form.Get("AvailabilityZone"),
		SnapshotID:         form.Get("SnapshotId"),
		VolumeType:         form.Get("VolumeType"),
		KmsKeyID:           form.Get("KmsKeyId"),
		Encrypted:          getFormBoolPtr(form, "Encrypted"),
		MultiAttachEnabled: getFormBoolPtr(form, "MultiAttachEnabled"),
		Tags:               parseTagSpecificationsForResourceType(form, "volume"),
	}

	for _, p := range []struct {
		key string
		dst **int
	}{{"Size", &req.Size}, {"Iops", &req.Iops}, {"Throughput", &req.Throughput}} {
		if err := setFormInt(form, p.key, p.dst); err != nil {
			return nil, err
		}
	}

	return req, nil
}

// CreateVolume handles the CreateVolume action. Honoured: AvailabilityZone,
// Size, SnapshotId, VolumeType, Iops, Throughput, Encrypted, KmsKeyId,
// MultiAttachEnabled and TagSpecification.N for the volume resource type.
// ClientToken, Outpost and DryRun are not supported.
func (s *Service) CreateVolume(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	req, err := parseCreateVolumeRequest(r.Form)
	if err != nil {
		handleError(w, err)

		return
	}

	vol, err := s.storage.CreateVolume(r.Context(), req)
	if err != nil {
		handleError(w, err)

		return
	}

	// AWS returns the volume in the creating state; it is available by the
	// time anything can describe it.
	xmlVol := convertToXMLVolume(vol)
	xmlVol.Status = volumeStateCreating
	xmlVol.RequestID = uuid.New().String()

	writeEC2XMLResponse(w, XMLCreateVolumeResponse{Xmlns: ec2XMLNS, XMLVolume: xmlVol})
}

// DeleteVolume handles the DeleteVolume action. DryRun is not supported.
func (s *Service) DeleteVolume(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("VolumeId")
	if !requireEC2Parameter(w, id == "", "VolumeId") {
		return
	}

	if err := s.storage.DeleteVolume(r.Context(), id); err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDeleteVolumeResponse{Xmlns: ec2XMLNS, RequestID: uuid.New().String(), Return: true})
}

// DescribeVolumes handles the DescribeVolumes action. Honoured: VolumeId.N,
// MaxResults, NextToken and the volume-id, status, availability-zone,
// volume-type, snapshot-id, size, encrypted, multi-attach-enabled,
// create-time, fast-restored, attachment.*, tag:<key> and tag-key filters.
// DryRun is not supported.
func (s *Service) DescribeVolumes(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	ids := parseIndexedListFromForm(r.Form, "VolumeId")

	page, err := parsePageRequest(r.Form, minVolumesMaxResults, maxVolumesMaxResults)
	if err != nil {
		handleError(w, err)

		return
	}

	if len(ids) > 0 && page.MaxResults > 0 {
		writeError(w, errCodeInvalidParameterCombination,
			"The parameter volumeSet cannot be used with the parameter maxResults", http.StatusBadRequest)

		return
	}

	vols, err := s.storage.DescribeVolumes(r.Context(), ids)
	if err != nil {
		handleError(w, err)

		return
	}

	vols, err = filterVolumes(vols, parseFiltersFromForm(r.Form))
	if err != nil {
		handleError(w, err)

		return
	}

	vols, next, err := paginate(vols, func(v *Volume) string { return v.VolumeID }, page)
	if err != nil {
		handleError(w, err)

		return
	}

	items := make([]XMLVolumeItem, 0, len(vols))
	for _, v := range vols {
		items = append(items, XMLVolumeItem{XMLVolume: convertToXMLVolume(v)})
	}

	writeEC2XMLResponse(w, XMLDescribeVolumesResponse{
		Xmlns:     ec2XMLNS,
		RequestID: uuid.New().String(),
		VolumeSet: XMLVolumeSet{Items: items},
		NextToken: next,
	})
}

// AttachVolume handles the AttachVolume action. DryRun and EbsCardIndex are
// not supported.
func (s *Service) AttachVolume(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	volumeID, instanceID, device := r.Form.Get("VolumeId"), r.Form.Get("InstanceId"), r.Form.Get("Device")

	if !requireEC2Parameter(w, device == "", "Device") ||
		!requireEC2Parameter(w, instanceID == "", "InstanceId") ||
		!requireEC2Parameter(w, volumeID == "", "VolumeId") {
		return
	}

	attachment, err := s.storage.AttachVolume(r.Context(), volumeID, instanceID, device)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLAttachVolumeResponse{
		Xmlns:               ec2XMLNS,
		RequestID:           uuid.New().String(),
		XMLVolumeAttachment: convertToXMLVolumeAttachment(attachment),
	})
}

// DetachVolume handles the DetachVolume action. Force and DryRun are not
// supported; a detach completes at once.
func (s *Service) DetachVolume(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	volumeID := r.Form.Get("VolumeId")
	if !requireEC2Parameter(w, volumeID == "", "VolumeId") {
		return
	}

	attachment, err := s.storage.DetachVolume(r.Context(), volumeID, r.Form.Get("InstanceId"), r.Form.Get("Device"))
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLDetachVolumeResponse{
		Xmlns:               ec2XMLNS,
		RequestID:           uuid.New().String(),
		XMLVolumeAttachment: convertToXMLVolumeAttachment(attachment),
	})
}

// convertToXMLVolume converts a Volume to its wire form.
func convertToXMLVolume(v *Volume) XMLVolume {
	attachments := make([]XMLVolumeAttachment, 0, len(v.Attachments))
	for i := range v.Attachments {
		attachments = append(attachments, convertToXMLVolumeAttachment(&v.Attachments[i]))
	}

	return XMLVolume{
		VolumeID:           v.VolumeID,
		Size:               v.Size,
		SnapshotID:         v.SnapshotID,
		AvailabilityZone:   v.AvailabilityZone,
		Status:             v.State,
		CreateTime:         formatEC2Time(v.CreateTime),
		AttachmentSet:      XMLVolumeAttachmentSet{Items: attachments},
		TagSet:             convertToXMLTagSet(v.Tags),
		VolumeType:         v.VolumeType,
		Iops:               v.Iops,
		Throughput:         v.Throughput,
		Encrypted:          v.Encrypted,
		KmsKeyID:           v.KmsKeyID,
		MultiAttachEnabled: v.MultiAttachEnabled,
	}
}

// convertToXMLVolumeAttachment converts a VolumeAttachment to its wire form.
func convertToXMLVolumeAttachment(a *VolumeAttachment) XMLVolumeAttachment {
	return XMLVolumeAttachment{
		VolumeID:            a.VolumeID,
		InstanceID:          a.InstanceID,
		Device:              a.Device,
		Status:              a.State,
		AttachTime:          formatEC2Time(a.AttachTime),
		DeleteOnTermination: a.DeleteOnTermination,
	}
}
