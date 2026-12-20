package ec2

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

// EBS volume constants.
const (
	volumeIDPrefix = "vol-"

	volumeStateCreating  = "creating"
	volumeStateAvailable = "available"
	volumeStateInUse     = "in-use"

	attachmentStateAttaching = "attaching"
	attachmentStateAttached  = "attached"
	attachmentStateDetaching = "detaching"

	volumeTypeGP2      = "gp2"
	volumeTypeGP3      = "gp3"
	volumeTypeIO1      = "io1"
	volumeTypeIO2      = "io2"
	volumeTypeST1      = "st1"
	volumeTypeSC1      = "sc1"
	volumeTypeStandard = "standard"

	// multiAttachInstanceLimit is the number of instances a Multi-Attach
	// volume can be attached to at once.
	multiAttachInstanceLimit = 16

	// maxDeviceNameLength bounds the device name of an attachment.
	maxDeviceNameLength = 32

	// gp2 volumes earn 3 IOPS per GiB between 100 and 16000.
	gp2IopsPerGiB = 3
	gp2MinIops    = 100
	gp2MaxIops    = 16000

	defaultGP3Throughput = 125

	errCodeInvalidVolumeNotFound      = "InvalidVolume.NotFound"
	errCodeInvalidVolumeIDMalformed   = "InvalidVolumeID.Malformed"
	errCodeVolumeInUse                = "VolumeInUse"
	errCodeInvalidVolumeZoneMismatch  = "InvalidVolume.ZoneMismatch"
	errCodeInvalidAttachmentNotFound  = "InvalidAttachment.NotFound"
	errCodeInvalidParameterDependency = "InvalidParameterDependency"
)

// volumeTypeSpec holds what the EC2 API reference publishes for a volume type:
// the size range, and the provisioned performance range when the type takes
// one. A zero iopsMax means the type does not provision IOPS.
type volumeTypeSpec struct {
	minSize, maxSize int
	iopsMin, iopsMax int
	// iopsRequired is set for the types that do not default IOPS.
	iopsRequired bool
	iopsDefault  int
	// throughput is set for the types that provision throughput.
	throughput                   bool
	throughputMin, throughputMax int
	multiAttach                  bool
}

var volumeTypes = map[string]*volumeTypeSpec{
	volumeTypeGP2: {minSize: 1, maxSize: 16384},
	volumeTypeGP3: {
		minSize: 1, maxSize: 65536, iopsMin: 3000, iopsMax: 80000, iopsDefault: 3000,
		throughput: true, throughputMin: 125, throughputMax: 2000,
	},
	volumeTypeIO1:      {minSize: 4, maxSize: 16384, iopsMin: 100, iopsMax: 64000, iopsRequired: true, multiAttach: true},
	volumeTypeIO2:      {minSize: 4, maxSize: 65536, iopsMin: 100, iopsMax: 256000, iopsRequired: true, multiAttach: true},
	volumeTypeST1:      {minSize: 125, maxSize: 16384},
	volumeTypeSC1:      {minSize: 125, maxSize: 16384},
	volumeTypeStandard: {minSize: 1, maxSize: 1024},
}

// clone returns a deep copy of the volume.
func (v *Volume) clone() *Volume {
	out := *v

	out.Attachments = slices.Clone(v.Attachments)
	out.Tags = slices.Clone(v.Tags)

	return &out
}

func volumeNotFound(id string) error {
	return &Error{
		Code:    errCodeInvalidVolumeNotFound,
		Message: fmt.Sprintf("The volume '%s' does not exist.", id),
	}
}

// checkVolumeID rejects an ID that is not shaped like a volume ID, which AWS
// answers before it looks the volume up.
func checkVolumeID(id string) error {
	if !hasResourceIDShape(id, volumeIDPrefix) {
		return &Error{
			Code:    errCodeInvalidVolumeIDMalformed,
			Message: fmt.Sprintf("The volume ID '%s' is malformed", id),
		}
	}

	return nil
}

// hasResourceIDShape reports whether id is the prefix followed by 8 or 17 hex
// digits, the two forms EC2 issues.
func hasResourceIDShape(id, prefix string) bool {
	hexPart, ok := strings.CutPrefix(id, prefix)
	if !ok || (len(hexPart) != 8 && len(hexPart) != resourceHexLength) {
		return false
	}

	for _, c := range hexPart {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}

	return true
}

// baselineIops is the IOPS AWS reports for a gp2 volume of the given size.
func baselineIops(size int) int {
	return min(max(size*gp2IopsPerGiB, gp2MinIops), gp2MaxIops)
}

// volumeParameters resolves the size, type and performance of a new volume
// from the request, defaulting from the snapshot and the volume type.
func volumeParameters(req *CreateVolumeRequest, snap *Snapshot) (volumeType string, size, iops, throughput int, err error) {
	volumeType = req.VolumeType
	if volumeType == "" {
		volumeType = volumeTypeGP2
	}

	spec, ok := volumeTypes[volumeType]
	if !ok {
		return "", 0, 0, 0, &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%s' for volumeType.", volumeType),
		}
	}

	size, err = resolveVolumeSize(req, snap, volumeType, spec)
	if err != nil {
		return "", 0, 0, 0, err
	}

	iops, err = resolveVolumeIops(req.Iops, volumeType, spec, size)
	if err != nil {
		return "", 0, 0, 0, err
	}

	throughput, err = resolveVolumeThroughput(req.Throughput, volumeType, spec)
	if err != nil {
		return "", 0, 0, 0, err
	}

	if req.MultiAttachEnabled != nil && *req.MultiAttachEnabled && !spec.multiAttach {
		return "", 0, 0, 0, &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: fmt.Sprintf("The parameter multi-attach-enabled is not supported for %s volumes.", volumeType),
		}
	}

	return volumeType, size, iops, throughput, nil
}

func resolveVolumeSize(req *CreateVolumeRequest, snap *Snapshot, volumeType string, spec *volumeTypeSpec) (int, error) {
	switch {
	case req.Size != nil:
		size := *req.Size

		if snap != nil && size < snap.VolumeSize {
			return 0, &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Volume of size %dGB is smaller than snapshot '%s', expect size >= %dGB",
					size, snap.SnapshotID, snap.VolumeSize),
			}
		}

		if size < spec.minSize {
			return 0, &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Volume of size %dGB is smaller than minimum of %dGB for %s volumes",
					size, spec.minSize, volumeType),
			}
		}

		if size > spec.maxSize {
			return 0, &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Volume of size %dGB is larger than maximum of %dGB for %s volumes",
					size, spec.maxSize, volumeType),
			}
		}

		return size, nil
	case snap != nil:
		return max(snap.VolumeSize, spec.minSize), nil
	}

	return 0, &Error{
		Code:    errCodeMissingParameter,
		Message: "The request must contain the parameter size or snapshot",
	}
}

func resolveVolumeIops(requested *int, volumeType string, spec *volumeTypeSpec, size int) (int, error) {
	if spec.iopsMax == 0 {
		if requested != nil {
			return 0, &Error{
				Code:    errCodeInvalidParameterCombination,
				Message: fmt.Sprintf("The parameter iops is not supported for %s volumes.", volumeType),
			}
		}

		if volumeType == volumeTypeGP2 {
			return baselineIops(size), nil
		}

		return 0, nil
	}

	if requested == nil {
		if spec.iopsRequired {
			return 0, &Error{
				Code:    errCodeMissingParameter,
				Message: "The request must contain the parameter iops",
			}
		}

		return spec.iopsDefault, nil
	}

	if *requested < spec.iopsMin || *requested > spec.iopsMax {
		return 0, &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Invalid iops: %d. Must be between %d and %d for %s volumes",
				*requested, spec.iopsMin, spec.iopsMax, volumeType),
		}
	}

	return *requested, nil
}

func resolveVolumeThroughput(requested *int, volumeType string, spec *volumeTypeSpec) (int, error) {
	if !spec.throughput {
		if requested != nil {
			return 0, &Error{
				Code:    errCodeInvalidParameterCombination,
				Message: fmt.Sprintf("The parameter throughput is not supported for %s volumes.", volumeType),
			}
		}

		return 0, nil
	}

	if requested == nil {
		return defaultGP3Throughput, nil
	}

	if *requested < spec.throughputMin || *requested > spec.throughputMax {
		return 0, &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Invalid throughput: %d. Must be between %d and %d for %s volumes",
				*requested, spec.throughputMin, spec.throughputMax, volumeType),
		}
	}

	return *requested, nil
}

// volumeEncryption resolves whether a new volume is encrypted and under which
// key. A volume made from an encrypted snapshot is always encrypted.
func (m *MemoryStorage) volumeEncryption(req *CreateVolumeRequest, snap *Snapshot) (encrypted bool, kmsKeyID string, err error) {
	encrypted = req.Encrypted != nil && *req.Encrypted

	if snap != nil && snap.Encrypted {
		encrypted = true
		kmsKeyID = snap.KmsKeyID
	}

	if req.KmsKeyID != "" {
		if !encrypted {
			return false, "", &Error{
				Code:    errCodeInvalidParameterDependency,
				Message: "The parameter KmsKeyId requires the parameter Encrypted to be set.",
			}
		}

		kmsKeyID = req.KmsKeyID
	}

	if encrypted && kmsKeyID == "" {
		kmsKeyID = m.defaultEBSKeyARN()
	}

	return encrypted, kmsKeyID, nil
}

// defaultEBSKeyARN is the AWS managed key volumes are encrypted under when the
// request names none.
func (m *MemoryStorage) defaultEBSKeyARN() string {
	return fmt.Sprintf("arn:aws:kms:%s:%s:alias/aws/ebs", m.region, service.AccountID())
}

// CreateVolume creates an EBS volume. The volume is available as soon as the
// call returns; the handler reports the creating state AWS returns first.
func (m *MemoryStorage) CreateVolume(_ context.Context, req *CreateVolumeRequest) (*Volume, error) {
	if req.AvailabilityZone == "" {
		return nil, &Error{
			Code:    errCodeMissingParameter,
			Message: "The request must contain the parameter AvailabilityZone",
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if _, err := selectZones(m.region, []string{req.AvailabilityZone}, nil, nil); err != nil {
		return nil, err
	}

	var snap *Snapshot

	if req.SnapshotID != "" {
		var err error

		if snap, err = m.snapshotLocked(req.SnapshotID); err != nil {
			return nil, err
		}
	}

	volumeType, size, iops, throughput, err := volumeParameters(req, snap)
	if err != nil {
		return nil, err
	}

	encrypted, kmsKeyID, err := m.volumeEncryption(req, snap)
	if err != nil {
		return nil, err
	}

	vol := &Volume{
		VolumeID:           newResourceID(volumeIDPrefix),
		AvailabilityZone:   req.AvailabilityZone,
		State:              volumeStateAvailable,
		VolumeType:         volumeType,
		SnapshotID:         req.SnapshotID,
		KmsKeyID:           kmsKeyID,
		Size:               size,
		Iops:               iops,
		Throughput:         throughput,
		Encrypted:          encrypted,
		MultiAttachEnabled: req.MultiAttachEnabled != nil && *req.MultiAttachEnabled,
		CreateTime:         time.Now(),
		Attachments:        []VolumeAttachment{},
		Tags:               slices.Clone(req.Tags),
	}

	m.Volumes[vol.VolumeID] = vol

	m.saveLocked()

	return vol.clone(), nil
}

// DeleteVolume deletes a volume that is not attached to an instance. The
// snapshots taken of it remain.
func (m *MemoryStorage) DeleteVolume(_ context.Context, id string) error {
	if err := checkVolumeID(id); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vol, ok := m.Volumes[id]
	if !ok {
		return volumeNotFound(id)
	}

	if len(vol.Attachments) > 0 {
		holders := make([]string, 0, len(vol.Attachments))
		for _, a := range vol.Attachments {
			holders = append(holders, a.InstanceID)
		}

		return &Error{
			Code:    errCodeVolumeInUse,
			Message: fmt.Sprintf("Volume %s is currently attached to {%s}", id, strings.Join(holders, ", ")),
		}
	}

	delete(m.Volumes, id)

	m.saveLocked()

	return nil
}

// DescribeVolumes describes volumes in ID order. An ID the account does not
// hold fails the whole request.
func (m *MemoryStorage) DescribeVolumes(_ context.Context, ids []string) ([]*Volume, error) {
	for _, id := range ids {
		if err := checkVolumeID(id); err != nil {
			return nil, err
		}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	for _, id := range ids {
		if _, ok := m.Volumes[id]; !ok {
			return nil, volumeNotFound(id)
		}
	}

	out := make([]*Volume, 0, len(m.Volumes))

	for id, v := range m.Volumes {
		if len(ids) == 0 || slices.Contains(ids, id) {
			out = append(out, v.clone())
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].VolumeID < out[j].VolumeID })

	return out, nil
}

// AttachVolume attaches a volume to a running or stopped instance in the same
// availability zone. The attachment is complete as soon as the call returns;
// the handler reports the attaching state AWS returns first.
func (m *MemoryStorage) AttachVolume(_ context.Context, volumeID, instanceID, device string) (*VolumeAttachment, error) {
	if err := checkVolumeID(volumeID); err != nil {
		return nil, err
	}

	if err := checkDeviceName(device); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	inst, ok := m.Instances[instanceID]
	if !ok {
		return nil, instanceNotFound(instanceID)
	}

	vol, ok := m.Volumes[volumeID]
	if !ok {
		return nil, volumeNotFound(volumeID)
	}

	if inst.State.Code != InstanceStateRunning && inst.State.Code != InstanceStateStopped {
		return nil, instanceStateError(instanceID, "attached a volume")
	}

	if vol.AvailabilityZone != m.instanceZoneLocked(inst) {
		return nil, &Error{
			Code: errCodeInvalidVolumeZoneMismatch,
			Message: fmt.Sprintf("The volume '%s' is not in the same availability zone as instance '%s'",
				volumeID, instanceID),
		}
	}

	if err := m.checkAttachableLocked(vol, inst, device); err != nil {
		return nil, err
	}

	attachment := VolumeAttachment{
		VolumeID:   volumeID,
		InstanceID: instanceID,
		Device:     device,
		State:      attachmentStateAttached,
		AttachTime: time.Now(),
	}

	vol.Attachments = append(vol.Attachments, attachment)
	vol.State = volumeStateInUse

	m.saveLocked()

	out := attachment
	out.State = attachmentStateAttaching

	return &out, nil
}

// checkDeviceName rejects an empty or over-long device name.
func checkDeviceName(device string) error {
	if strings.TrimSpace(device) == "" || len(device) > maxDeviceNameLength {
		return &Error{
			Code:    errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%s' for unixDevice. Attachment point %s is invalid", device, device),
		}
	}

	return nil
}

// checkAttachableLocked reports why the volume cannot be attached to the
// instance as device: the volume is held by another instance without
// Multi-Attach, is already attached to this one, or the device name is taken.
// The caller must hold the lock.
func (m *MemoryStorage) checkAttachableLocked(vol *Volume, inst *Instance, device string) error {
	for _, a := range vol.Attachments {
		if a.InstanceID == inst.InstanceID || !vol.MultiAttachEnabled {
			return &Error{
				Code:    errCodeVolumeInUse,
				Message: fmt.Sprintf("%s is already attached to an instance", vol.VolumeID),
			}
		}
	}

	if len(vol.Attachments) >= multiAttachInstanceLimit {
		return &Error{
			Code: "AttachmentLimitExceeded",
			Message: fmt.Sprintf("Volume '%s' is attached to %d instances, which is as many as a Multi-Attach enabled volume can be attached to",
				vol.VolumeID, multiAttachInstanceLimit),
		}
	}

	for _, other := range m.Volumes {
		for _, a := range other.Attachments {
			if a.InstanceID == inst.InstanceID && a.Device == device {
				return &Error{
					Code:    errInvalidParameter,
					Message: fmt.Sprintf("Invalid value '%s' for unixDevice. Attachment point %s is already in use", device, device),
				}
			}
		}
	}

	return nil
}

// DetachVolume detaches a volume from the instance holding it. InstanceID and
// device, when given, must name the attachment.
func (m *MemoryStorage) DetachVolume(_ context.Context, volumeID, instanceID, device string) (*VolumeAttachment, error) {
	if err := checkVolumeID(volumeID); err != nil {
		return nil, err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	vol, ok := m.Volumes[volumeID]
	if !ok {
		return nil, volumeNotFound(volumeID)
	}

	if len(vol.Attachments) == 0 {
		return nil, &Error{
			Code:    errCodeIncorrectState,
			Message: fmt.Sprintf("Volume '%s' is in the '%s' state.", volumeID, vol.State),
		}
	}

	idx := slices.IndexFunc(vol.Attachments, func(a VolumeAttachment) bool {
		return (instanceID == "" || a.InstanceID == instanceID) && (device == "" || a.Device == device)
	})
	if idx < 0 {
		return nil, attachmentNotFound(volumeID, instanceID, device)
	}

	out := vol.Attachments[idx]
	out.State = attachmentStateDetaching

	vol.Attachments = slices.Delete(vol.Attachments, idx, idx+1)
	if len(vol.Attachments) == 0 {
		vol.State = volumeStateAvailable
	}

	m.saveLocked()

	return &out, nil
}

// attachmentNotFound is the error for a detach that names an attachment the
// volume does not hold.
func attachmentNotFound(volumeID, instanceID, device string) error {
	msg := fmt.Sprintf("The volume '%s' is not attached", volumeID)
	if instanceID != "" {
		msg += fmt.Sprintf(" to instance '%s'", instanceID)
	}

	if device != "" {
		msg += fmt.Sprintf(" as device '%s'", device)
	}

	return &Error{Code: errCodeInvalidAttachmentNotFound, Message: msg + "."}
}

// detachInstanceVolumesLocked detaches every volume from a terminated
// instance. The volumes survive: only a root volume, which kumo does not
// model, is deleted on termination. The caller must hold the lock.
func (m *MemoryStorage) detachInstanceVolumesLocked(instanceID string) {
	for _, vol := range m.Volumes {
		vol.Attachments = slices.DeleteFunc(vol.Attachments, func(a VolumeAttachment) bool {
			return a.InstanceID == instanceID
		})

		if len(vol.Attachments) == 0 {
			vol.State = volumeStateAvailable
		}
	}
}

// launchZoneLocked resolves the availability zone of the instances a request
// launches: Placement.AvailabilityZone, else the zone of the subnet the request
// names, else the default zone. The caller must hold the lock.
func (m *MemoryStorage) launchZoneLocked(req *RunInstancesRequest) (string, error) {
	if req.PlacementAZ != "" {
		if _, err := selectZones(m.region, []string{req.PlacementAZ}, nil, nil); err != nil {
			return "", err
		}

		return req.PlacementAZ, nil
	}

	if subnet, ok := m.Subnets[req.SubnetID]; ok {
		return subnet.AvailabilityZone, nil
	}

	return defaultZoneName(m.region), nil
}

// instanceZoneLocked returns the availability zone of the instance, which is
// the default zone for an instance stored before kumo tracked placement.
func (m *MemoryStorage) instanceZoneLocked(inst *Instance) string {
	if inst.AvailabilityZone == "" {
		return defaultZoneName(m.region)
	}

	return inst.AvailabilityZone
}

// instanceViewLocked returns a copy of the instance with its placement and the
// volumes attached to it as block device mappings. The caller must hold the lock.
func (m *MemoryStorage) instanceViewLocked(inst *Instance) *Instance {
	out := inst.clone()
	out.AvailabilityZone = m.instanceZoneLocked(inst)

	for _, vol := range m.Volumes {
		for _, a := range vol.Attachments {
			if a.InstanceID == inst.InstanceID {
				out.BlockDeviceMappings = append(out.BlockDeviceMappings, InstanceBlockDeviceMapping{
					DeviceName:          a.Device,
					VolumeID:            vol.VolumeID,
					Status:              a.State,
					AttachTime:          a.AttachTime,
					DeleteOnTermination: a.DeleteOnTermination,
				})
			}
		}
	}

	sort.Slice(out.BlockDeviceMappings, func(i, j int) bool {
		return out.BlockDeviceMappings[i].DeviceName < out.BlockDeviceMappings[j].DeviceName
	})

	return out
}

// volumeFilters are the DescribeVolumes filters kumo evaluates, each mapped to
// the values a volume holds for it.
var volumeFilters = map[string]func(*Volume) []string{
	"volume-id":                func(v *Volume) []string { return []string{v.VolumeID} },
	filterNameStatus:           func(v *Volume) []string { return []string{v.State} },
	filterNameAvailabilityZone: func(v *Volume) []string { return []string{v.AvailabilityZone} },
	"volume-type":              func(v *Volume) []string { return []string{v.VolumeType} },
	"snapshot-id":              func(v *Volume) []string { return nonEmpty(v.SnapshotID) },
	"size":                     func(v *Volume) []string { return []string{fmt.Sprint(v.Size)} },
	"encrypted":                func(v *Volume) []string { return []string{boolString(v.Encrypted)} },
	"multi-attach-enabled": func(v *Volume) []string {
		return []string{boolString(v.MultiAttachEnabled)}
	},
	"create-time": func(v *Volume) []string { return []string{formatEC2Time(v.CreateTime)} },
	// kumo does not restore volumes from fast snapshot restore.
	"fast-restored":          func(*Volume) []string { return []string{valueFalse} },
	"attachment.instance-id": attachmentValues(func(a VolumeAttachment) string { return a.InstanceID }),
	"attachment.device":      attachmentValues(func(a VolumeAttachment) string { return a.Device }),
	"attachment.status":      attachmentValues(func(a VolumeAttachment) string { return a.State }),
	"attachment.delete-on-termination": attachmentValues(func(a VolumeAttachment) string {
		return boolString(a.DeleteOnTermination)
	}),
	"attachment.attach-time": attachmentValues(func(a VolumeAttachment) string { return formatEC2Time(a.AttachTime) }),
}

// attachmentValues builds the filter getter for an attribute of a volume's
// attachments.
func attachmentValues(get func(VolumeAttachment) string) func(*Volume) []string {
	return func(v *Volume) []string {
		out := make([]string, 0, len(v.Attachments))
		for _, a := range v.Attachments {
			out = append(out, get(a))
		}

		return out
	}
}

func boolString(b bool) string {
	if b {
		return valueTrue
	}

	return valueFalse
}

// filterVolumes returns the volumes that satisfy every filter, keeping their
// order. An unknown filter name is an error, as in AWS.
func filterVolumes(vols []*Volume, filters map[string][]string) ([]*Volume, error) {
	if err := validateTaggedFilterNames(filters, filterNamesOf(volumeFilters, "tag-key")...); err != nil {
		return nil, err
	}

	if len(filters) == 0 {
		return vols, nil
	}

	out := make([]*Volume, 0, len(vols))

	for _, v := range vols {
		if matchFilterValues(filters, func(name string) []string {
			if get, ok := volumeFilters[name]; ok {
				return get(v)
			}

			return tagFilterValues(v.Tags, name)
		}) {
			out = append(out, v)
		}
	}

	return out, nil
}
