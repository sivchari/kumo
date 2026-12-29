package ec2

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/sivchari/kumo/internal/service"
)

const (
	instanceIDPrefix    = "i-"
	reservationIDPrefix = "r-"
)

// plannedVolume is an EBS volume a launch creates for each instance, with its
// parameters resolved and checked.
type plannedVolume struct {
	device              string
	volumeType          string
	size                int
	iops                int
	throughput          int
	encrypted           bool
	kmsKeyID            string
	snapshotID          string
	deleteOnTermination bool
}

// launchPlan is what a RunInstances request resolves to before any instance
// exists, so that a request that cannot launch changes nothing.
type launchPlan struct {
	zone       string
	subnet     *Subnet
	rootDevice string
	volumes    []plannedVolume
	groups     []GroupIdentifier
	cores      int
	threads    int
	credits    string
}

// lookupImage returns the catalog image, or nil when kumo does not know it.
func lookupImage(id string) *imageInfo {
	for i := range imageCatalog {
		if imageCatalog[i].ID == id {
			return &imageCatalog[i]
		}
	}

	return nil
}

// RunInstances launches instances and returns them as pending; they read as
// running from then on. An image outside the catalog launches with the root
// volume of the default image, since kumo holds no real images.
func (m *MemoryStorage) RunInstances(_ context.Context, req *RunInstancesRequest) ([]*Instance, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	count := max(req.MaxCount, req.MinCount, 1)

	// A repeated client token answers with the launch it made.
	earlier, earlierID, digest, err := m.earlierLaunchLocked(req)
	if err != nil || earlier != nil {
		return earlier, earlierID, err
	}

	plan, err := m.planLaunchLocked(req)
	if err != nil {
		return nil, "", err
	}

	now := time.Now()
	reservationID := newResourceID(reservationIDPrefix)
	instances := make([]*Instance, 0, count)

	for range count {
		ip, err := m.launchAddressLocked(plan.subnet, req.PrivateIPAddress)
		if err != nil {
			m.rollbackLaunchLocked(instances)

			return nil, "", err
		}

		instance := m.newInstanceLocked(req, plan, ip, now)
		instance.ClientToken, instance.LaunchDigest = req.Launch.ClientToken, digest

		if launchesWithPublicIP(plan.subnet, req.Launch.Network.AssociatePublicIP) {
			instance.PublicIPAddress = m.newPublicIPLocked()
			instance.AutoAssignPublicIP = true
		}

		instances = append(instances, instance)
		m.Instances[instance.InstanceID] = instance
		m.attachLaunchVolumesLocked(instance, plan, req.Launch.VolumeTags, now)

		if plan.subnet != nil {
			plan.subnet.AvailableIPAddressCount--
		}
	}

	m.Reservations[reservationID] = &Reservation{
		ReservationID: reservationID,
		OwnerID:       service.AccountID(),
		Instances:     instances,
	}

	m.saveLocked()

	return m.pendingViewsLocked(instances), reservationID, nil
}

// pendingViewsLocked returns the instances as a launch answers with them. The
// caller must hold the lock.
func (m *MemoryStorage) pendingViewsLocked(instances []*Instance) []*Instance {
	launched := make([]*Instance, 0, len(instances))

	for i, inst := range instances {
		// AWS answers a launch with pending instances. kumo completes it at
		// once, so only this response shows them so.
		view := m.instanceViewLocked(inst)
		view.LaunchIndex = i
		view.State = InstanceState{Code: InstanceStatePending, Name: InstanceStateNamePending}
		launched = append(launched, view)
	}

	return launched
}

// rollbackLaunchLocked removes the instances of a launch that failed part way,
// with their volumes. The caller must hold the lock.
func (m *MemoryStorage) rollbackLaunchLocked(instances []*Instance) {
	for _, inst := range instances {
		m.releaseInstanceAddressLocked(inst)
		m.deleteInstanceVolumesLocked(inst.InstanceID, true)
		delete(m.Instances, inst.InstanceID)
	}
}

// planLaunchLocked resolves and checks everything a launch needs. The caller
// must hold the lock.
func (m *MemoryStorage) planLaunchLocked(req *RunInstancesRequest) (*launchPlan, error) {
	plan := &launchPlan{}

	if err := m.resolveLaunchTargetLocked(req, plan); err != nil {
		return nil, err
	}

	groups, err := m.launchGroupsLocked(req, plan.subnet)
	if err != nil {
		return nil, err
	}

	plan.groups = groups

	if err := m.planLaunchVolumesLocked(req, plan); err != nil {
		return nil, err
	}

	if err := resolveCPUOptions(req, plan); err != nil {
		return nil, err
	}

	credits, err := resolveCPUCredits(req.InstanceType, req.Launch.CPUCredits)
	if err != nil {
		return nil, err
	}

	plan.credits = credits

	return plan, nil
}

// resolveLaunchTargetLocked finds the subnet and the availability zone of the
// instances a request launches: the subnet the request names, which fixes the
// zone, else Placement.AvailabilityZone, else the default zone. The caller
// must hold the lock.
func (m *MemoryStorage) resolveLaunchTargetLocked(req *RunInstancesRequest, plan *launchPlan) error {
	if req.SubnetID != "" {
		subnet, ok := m.Subnets[req.SubnetID]
		if !ok {
			return &Error{
				Code:    errCodeInvalidSubnetIDNotFound,
				Message: fmt.Sprintf("The subnet ID '%s' does not exist", req.SubnetID),
			}
		}

		if req.PlacementAZ != "" && req.PlacementAZ != subnet.AvailabilityZone {
			return &Error{
				Code: errInvalidParameter,
				Message: fmt.Sprintf("Value (%s) for parameter availabilityZone is invalid. Subnet '%s' is in the availability zone %s",
					req.PlacementAZ, subnet.SubnetID, subnet.AvailabilityZone),
			}
		}

		plan.subnet = subnet
		plan.zone = subnet.AvailabilityZone

		return nil
	}

	if req.PlacementAZ != "" {
		if _, err := selectZones(m.region, []string{req.PlacementAZ}, nil, nil); err != nil {
			return err
		}

		plan.zone = req.PlacementAZ

		return nil
	}

	plan.zone = defaultZoneName(m.region)

	return nil
}

// GroupNameWithSubnet is the error of a launch into a subnet that gives
// security groups by name: AWS takes only their IDs there.
func GroupNameWithSubnet() *Error {
	return &Error{
		Code:    errCodeInvalidParameterCombination,
		Message: "The parameter groupName cannot be used with the parameter subnet",
	}
}

// launchGroupsLocked resolves the security groups of the new instances. In a
// subnet they are given by ID and must belong to its VPC, and a request that
// gives none gets the VPC default group. Outside a subnet the groups are named
// or identified, as before kumo tracked the VPC of an instance. The caller must
// hold the lock.
func (m *MemoryStorage) launchGroupsLocked(req *RunInstancesRequest, subnet *Subnet) ([]GroupIdentifier, error) {
	if subnet == nil {
		return m.resolveSecurityGroups(req.SecurityGroupIDs, req.SecurityGroups), nil
	}

	if len(req.SecurityGroups) > 0 {
		return nil, GroupNameWithSubnet()
	}

	return m.networkInterfaceGroupsLocked(subnet, req.SecurityGroupIDs)
}

// launchAddressLocked picks the private IPv4 address of a new instance: in the
// subnet when there is one, else a random address as before kumo tracked
// subnets. The caller must hold the lock.
func (m *MemoryStorage) launchAddressLocked(subnet *Subnet, requested string) (string, error) {
	if subnet == nil {
		if requested != "" {
			return requested, nil
		}

		return generatePrivateIP(), nil
	}

	return m.subnetIPLocked(subnet, requested)
}

// launchesWithPublicIP reports whether a new instance gets a public IPv4
// address: the request's choice, else the subnet's. An instance outside a
// subnet gets none.
func launchesWithPublicIP(subnet *Subnet, requested *bool) bool {
	if subnet == nil {
		return false
	}

	if requested != nil {
		return *requested
	}

	return subnet.MapPublicIPOnLaunch
}

// releaseInstanceAddressLocked returns the subnet address of an instance. The
// caller must hold the lock.
func (m *MemoryStorage) releaseInstanceAddressLocked(inst *Instance) {
	if subnet, ok := m.Subnets[inst.SubnetID]; ok {
		subnet.AvailableIPAddressCount++
	}
}

// newInstanceLocked builds one instance of a launch.
func (m *MemoryStorage) newInstanceLocked(req *RunInstancesRequest, plan *launchPlan, ip string, now time.Time) *Instance {
	l := &req.Launch

	inst := &Instance{
		InstanceID:            newResourceID(instanceIDPrefix),
		ImageID:               req.ImageID,
		InstanceType:          req.InstanceType,
		State:                 InstanceState{Code: InstanceStateRunning, Name: InstanceStateNameRunning},
		PrivateIPAddress:      ip,
		KeyName:               req.KeyName,
		LaunchTime:            now,
		SecurityGroups:        slices.Clone(plan.groups),
		Tags:                  slices.Clone(l.Tags),
		AvailabilityZone:      plan.zone,
		DisableAPITermination: l.DisableAPITermination,
		DisableAPIStop:        l.DisableAPIStop,
		EbsOptimized:          l.EbsOptimized,
		UserData:              l.UserData,
		ShutdownBehavior:      l.ShutdownBehavior,
		MonitoringEnabled:     l.Monitoring,
		CPUCredits:            plan.credits,
		CPUCoreCount:          plan.cores,
		CPUThreadsPerCore:     plan.threads,
		HibernationConfigured: l.HibernationConfigured,
		EnclaveEnabled:        l.EnclaveEnabled,
		Tenancy:               l.Tenancy,
		IamInstanceProfileARN: l.IamInstanceProfileARN,
		Metadata:              l.Metadata.resolved(),
		RootDeviceName:        plan.rootDevice,
	}

	if plan.subnet != nil {
		inst.SubnetID = plan.subnet.SubnetID
		inst.VpcID = plan.subnet.VpcID
	}

	if l.Spot {
		inst.Lifecycle = instanceLifecycleSpot
	}

	return inst
}

// planLaunchVolumesLocked resolves the EBS volumes each instance gets: the
// root volume of the image, as the request's block device mappings change it,
// and a volume for every other mapping. The caller must hold the lock.
func (m *MemoryStorage) planLaunchVolumesLocked(req *RunInstancesRequest, plan *launchPlan) error {
	img := lookupImage(req.ImageID)

	root := rootVolumeDefaults(img)
	plan.rootDevice = root.device

	seen := make(map[string]bool)

	var others []BlockDeviceSpec

	var rootSpec *BlockDeviceSpec

	for i := range req.Launch.BlockDevices {
		spec := &req.Launch.BlockDevices[i]

		if seen[spec.DeviceName] {
			return &Error{
				Code:    errCodeInvalidBlockDeviceMapping,
				Message: fmt.Sprintf("Duplicate device name '%s' in the block device mappings", spec.DeviceName),
			}
		}

		seen[spec.DeviceName] = true

		if spec.DeviceName == root.device {
			rootSpec = spec

			continue
		}

		others = append(others, *spec)
	}

	rootVol, err := m.planRootVolumeLocked(&root, rootSpec)
	if err != nil {
		return err
	}

	plan.volumes = []plannedVolume{rootVol}

	for i := range others {
		if others[i].NoDevice || !others[i].HasEbs {
			continue
		}

		vol, err := m.planExtraVolumeLocked(&others[i])
		if err != nil {
			return err
		}

		plan.volumes = append(plan.volumes, vol)
	}

	return nil
}

// rootVolumeDefaults are the root volume an image provides.
func rootVolumeDefaults(img *imageInfo) plannedVolume {
	if img == nil {
		return plannedVolume{
			device:              defaultRootDevice,
			volumeType:          volumeTypeGP3,
			size:                defaultRootVolumeSize,
			deleteOnTermination: true,
		}
	}

	return plannedVolume{
		device:              img.RootDeviceName,
		volumeType:          img.VolumeType,
		size:                img.VolumeSize,
		snapshotID:          img.SnapshotID,
		deleteOnTermination: true,
	}
}

// planRootVolumeLocked applies the block device mapping of the root device, if
// the request has one, to the root volume of the image. The caller must hold
// the lock.
func (m *MemoryStorage) planRootVolumeLocked(root *plannedVolume, spec *BlockDeviceSpec) (plannedVolume, error) {
	req := &CreateVolumeRequest{VolumeType: root.volumeType, Size: &root.size}
	deleteOnTermination := root.deleteOnTermination

	if spec != nil && spec.HasEbs {
		var err error

		if deleteOnTermination, err = overrideRootVolume(req, root, &spec.Ebs); err != nil {
			return plannedVolume{}, err
		}
	}

	// The root volume of an image is restored from its snapshot, which a
	// volume cannot be smaller than. An image kumo does not know has none.
	var snap *Snapshot

	if root.snapshotID != "" {
		snap = &Snapshot{SnapshotID: root.snapshotID, VolumeSize: root.size}
	}

	return m.resolvePlannedVolumeLocked(root.device, req, snap, root.snapshotID, deleteOnTermination)
}

// overrideRootVolume applies the Ebs member of the root device's block device
// mapping to the request that creates the root volume, and returns whether the
// volume is deleted on termination.
func overrideRootVolume(req *CreateVolumeRequest, root *plannedVolume, e *EbsBlockDeviceSpec) (bool, error) {
	if e.VolumeType != "" {
		req.VolumeType = e.VolumeType
	}

	if e.VolumeSize != nil {
		if root.snapshotID != "" && *e.VolumeSize < root.size {
			return false, &Error{
				Code: errCodeInvalidBlockDeviceMapping,
				Message: fmt.Sprintf("Volume of size %dGB is smaller than snapshot '%s', expect size >= %dGB",
					*e.VolumeSize, root.snapshotID, root.size),
			}
		}

		req.Size = e.VolumeSize
	}

	req.Iops, req.Throughput, req.Encrypted, req.KmsKeyID = e.Iops, e.Throughput, e.Encrypted, e.KmsKeyID

	if e.DeleteOnTermination != nil {
		return *e.DeleteOnTermination, nil
	}

	return root.deleteOnTermination, nil
}

// planExtraVolumeLocked resolves a block device mapping of a device other than
// the root. The caller must hold the lock.
func (m *MemoryStorage) planExtraVolumeLocked(spec *BlockDeviceSpec) (plannedVolume, error) {
	e := &spec.Ebs

	req := &CreateVolumeRequest{
		VolumeType: e.VolumeType,
		Size:       e.VolumeSize,
		Iops:       e.Iops,
		Throughput: e.Throughput,
		Encrypted:  e.Encrypted,
		KmsKeyID:   e.KmsKeyID,
		SnapshotID: e.SnapshotID,
	}

	var snap *Snapshot

	if e.SnapshotID != "" {
		var err error

		if snap, err = m.snapshotLocked(e.SnapshotID); err != nil {
			return plannedVolume{}, err
		}
	}

	deleteOnTermination := e.DeleteOnTermination == nil || *e.DeleteOnTermination

	return m.resolvePlannedVolumeLocked(spec.DeviceName, req, snap, e.SnapshotID, deleteOnTermination)
}

// resolvePlannedVolumeLocked checks the parameters of a volume against what AWS
// allows for its type and settles the defaults. The caller must hold the lock.
func (m *MemoryStorage) resolvePlannedVolumeLocked(device string, req *CreateVolumeRequest, snap *Snapshot, snapshotID string, deleteOnTermination bool) (plannedVolume, error) {
	volumeType, size, iops, throughput, err := volumeParameters(req, snap)
	if err != nil {
		return plannedVolume{}, err
	}

	encrypted, kmsKeyID, err := m.volumeEncryption(req, snap)
	if err != nil {
		return plannedVolume{}, err
	}

	return plannedVolume{
		device:              device,
		volumeType:          volumeType,
		size:                size,
		iops:                iops,
		throughput:          throughput,
		encrypted:           encrypted,
		kmsKeyID:            kmsKeyID,
		snapshotID:          snapshotID,
		deleteOnTermination: deleteOnTermination,
	}, nil
}

// attachLaunchVolumesLocked creates the planned volumes of a new instance and
// attaches them. The caller must hold the lock.
func (m *MemoryStorage) attachLaunchVolumesLocked(inst *Instance, plan *launchPlan, tags []Tag, now time.Time) {
	for _, p := range plan.volumes {
		vol := &Volume{
			VolumeID:         newResourceID(volumeIDPrefix),
			AvailabilityZone: plan.zone,
			State:            volumeStateInUse,
			VolumeType:       p.volumeType,
			SnapshotID:       p.snapshotID,
			KmsKeyID:         p.kmsKeyID,
			Size:             p.size,
			Iops:             p.iops,
			Throughput:       p.throughput,
			Encrypted:        p.encrypted,
			CreateTime:       now,
			Tags:             slices.Clone(tags),
		}

		vol.Attachments = []VolumeAttachment{{
			VolumeID:            vol.VolumeID,
			InstanceID:          inst.InstanceID,
			Device:              p.device,
			State:               attachmentStateAttached,
			AttachTime:          now,
			DeleteOnTermination: p.deleteOnTermination,
		}}

		m.Volumes[vol.VolumeID] = vol
	}
}

// resolveCPUOptions checks the requested core and thread counts against what
// the instance type allows, and settles the unset one at the type's default.
// An instance type kumo does not describe takes the request as it is.
func resolveCPUOptions(req *RunInstancesRequest, plan *launchPlan) error {
	cores, threads := req.Launch.CPUCoreCount, req.Launch.CPUThreadsPerCore

	if cores == 0 && threads == 0 {
		return nil
	}

	info := lookupInstanceType(req.InstanceType)
	if info == nil {
		plan.cores, plan.threads = cores, threads

		return nil
	}

	if len(info.ValidCores) == 0 {
		return &Error{
			Code:    errCodeInvalidParameterCombination,
			Message: fmt.Sprintf("The instance type '%s' does not support CPU options.", info.InstanceType),
		}
	}

	if cores == 0 {
		cores = info.DefaultCores
	}

	if threads == 0 {
		threads = info.DefaultThreads
	}

	if !slices.Contains(info.ValidCores, cores) {
		return &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%d' for CoreCount. The instance type '%s' supports %s cores.",
				cores, info.InstanceType, joinInts(info.ValidCores)),
		}
	}

	if !slices.Contains(info.ValidThreadsPerCore, threads) {
		return &Error{
			Code: errInvalidParameter,
			Message: fmt.Sprintf("Invalid value '%d' for ThreadsPerCore. The instance type '%s' supports %s threads per core.",
				threads, info.InstanceType, joinInts(info.ValidThreadsPerCore)),
		}
	}

	plan.cores, plan.threads = cores, threads

	return nil
}

// resolveCPUCredits checks the requested credit option and returns the option
// the instance runs with: the request's, else the default of its family. A
// type that is not burstable has none.
func resolveCPUCredits(instanceType, requested string) (string, error) {
	info := lookupInstanceType(instanceType)

	if info == nil {
		return requested, nil
	}

	if !info.BurstablePerformanceSupported {
		if requested != "" {
			return "", &Error{
				Code:    errCodeInvalidParameterCombination,
				Message: fmt.Sprintf("The instance type '%s' does not support a credit specification.", instanceType),
			}
		}

		return "", nil
	}

	if requested != "" {
		return requested, nil
	}

	return defaultCPUCredits(instanceType), nil
}

// defaultCPUCredits is the credit option of a burstable instance launched
// without one: T2 instances run standard, later T families unlimited.
func defaultCPUCredits(instanceType string) string {
	if strings.HasPrefix(instanceType, "t2.") {
		return cpuCreditsStandard
	}

	return cpuCreditsUnlimited
}

// deleteInstanceVolumesLocked detaches the volumes of an instance and deletes
// those flagged DeleteOnTermination that no other instance holds; with force
// every volume of the instance is deleted. The caller must hold the lock.
func (m *MemoryStorage) deleteInstanceVolumesLocked(instanceID string, force bool) {
	for id, vol := range m.Volumes {
		held := false
		deleteWith := false

		vol.Attachments = slices.DeleteFunc(vol.Attachments, func(a VolumeAttachment) bool {
			if a.InstanceID != instanceID {
				return false
			}

			held = true
			deleteWith = a.DeleteOnTermination || force

			return true
		})

		if !held {
			continue
		}

		if deleteWith && len(vol.Attachments) == 0 {
			delete(m.Volumes, id)

			continue
		}

		if len(vol.Attachments) == 0 {
			vol.State = volumeStateAvailable
		}
	}
}
