package ec2

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/sivchari/kumo/internal/service"
)

// RunInstances handles the RunInstances action.
func (s *Service) RunInstances(w http.ResponseWriter, r *http.Request) {
	var req RunInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !decodeEC2Form(w, r) {
		return
	}

	if err := s.prepareLaunch(r.Context(), &req, r.Form); err != nil {
		handleError(w, err)

		return
	}

	instances, reservationID, err := s.storage.RunInstances(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlInstances := make([]XMLInstance, 0, len(instances))
	for _, inst := range instances {
		xmlInstances = append(xmlInstances, convertToXMLInstance(inst))
	}

	writeEC2XMLResponse(w, XMLRunInstancesResponse{
		Xmlns:         ec2XMLNS,
		RequestID:     uuid.New().String(),
		ReservationID: reservationID,
		OwnerID:       service.AccountID(),
		InstancesSet:  XMLInstancesSet{Items: xmlInstances},
	})
}

// prepareLaunch completes a RunInstances request, from a launch template when
// it names one, and resolves its image alias.
func (s *Service) prepareLaunch(ctx context.Context, req *RunInstancesRequest, form url.Values) error {
	if err := s.completeRequest(ctx, req, form); err != nil {
		return err
	}

	return s.ResolveImageAlias(ctx, req)
}

// completeRequest reads the parameters of a RunInstances request, overlaid on
// those of its launch template when it names one.
func (s *Service) completeRequest(ctx context.Context, req *RunInstancesRequest, form url.Values) error {
	if !hasParam(form, launchTemplateParam) {
		return completeLaunch(req, form)
	}

	ref := launchTemplateRefFromForm(form, launchTemplateParam+".")
	ref.Version = form.Get(launchTemplateParam + ".Version")

	t, err := s.storage.ResolveLaunchTemplate(ctx, ref)
	if err != nil {
		return fmt.Errorf("resolve launch template failed: %w", err)
	}

	return t.apply(req, form)
}

// TerminateInstances handles the TerminateInstances action.
func (s *Service) TerminateInstances(w http.ResponseWriter, r *http.Request) {
	var req TerminateInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, len(req.InstanceIDs) == 0, "InstanceIds") {
		return
	}

	changes, err := s.storage.TerminateInstances(r.Context(), req.InstanceIDs)
	// A refused request can still have terminated instances of another zone.
	s.instanceStateChanged(r.Context(), req.InstanceIDs)

	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLTerminateInstancesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		InstancesSet: convertToXMLInstanceStateChangeSet(changes),
	})
}

// DescribeInstances handles the DescribeInstances action. It honours
// InstanceId.N, Filter.N, MaxResults and NextToken; IncludeManagedResources is
// not supported.
func (s *Service) DescribeInstances(w http.ResponseWriter, r *http.Request) {
	var req DescribeInstancesRequest
	if !decodeEC2Request(w, r, &req) || !decodeEC2Form(w, r) {
		return
	}

	selection, err := parseInstanceSelection(r.Form, req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	reservations, err := s.storage.DescribeInstances(r.Context(), req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	addresses, err := s.storage.DescribeAddresses(r.Context(), nil, nil)
	if err != nil {
		handleError(w, err)

		return
	}

	reservations, next, err := selection.apply(reservations, addresses)
	if err != nil {
		handleError(w, err)

		return
	}

	xmlReservations := make([]XMLReservation, 0, len(reservations))

	for _, res := range reservations {
		xmlInstances := make([]XMLInstance, 0, len(res.Instances))
		for _, inst := range res.Instances {
			xmlInstances = append(xmlInstances, convertToXMLInstance(inst))
		}

		xmlReservations = append(xmlReservations, XMLReservation{
			ReservationID: res.ReservationID,
			OwnerID:       res.OwnerID,
			InstancesSet:  XMLInstancesSet{Items: xmlInstances},
		})
	}

	writeEC2XMLResponse(w, XMLDescribeInstancesResponse{
		Xmlns:          ec2XMLNS,
		RequestID:      uuid.New().String(),
		ReservationSet: XMLReservationSet{Items: xmlReservations},
		NextToken:      next,
	})
}

// StartInstances handles the StartInstances action.
func (s *Service) StartInstances(w http.ResponseWriter, r *http.Request) {
	var req StartInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, len(req.InstanceIDs) == 0, "InstanceIds") {
		return
	}

	changes, err := s.storage.StartInstances(r.Context(), req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLStartInstancesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		InstancesSet: convertToXMLInstanceStateChangeSet(changes),
	})
}

// StopInstances handles the StopInstances action.
func (s *Service) StopInstances(w http.ResponseWriter, r *http.Request) {
	var req StopInstancesRequest
	if !decodeEC2Request(w, r, &req) {
		return
	}

	if !requireEC2Parameter(w, len(req.InstanceIDs) == 0, "InstanceIds") {
		return
	}

	changes, err := s.storage.StopInstances(r.Context(), req.InstanceIDs)
	if err != nil {
		handleError(w, err)

		return
	}

	s.instanceStateChanged(r.Context(), req.InstanceIDs)

	writeEC2XMLResponse(w, XMLStopInstancesResponse{
		Xmlns:        ec2XMLNS,
		RequestID:    uuid.New().String(),
		InstancesSet: convertToXMLInstanceStateChangeSet(changes),
	})
}

// convertToXMLInstance converts an Instance to XMLInstance.
func convertToXMLInstance(inst *Instance) XMLInstance {
	groupSet := make([]XMLGroupIdentifier, 0, len(inst.SecurityGroups))
	for _, sg := range inst.SecurityGroups {
		groupSet = append(groupSet, XMLGroupIdentifier(sg))
	}

	out := XMLInstance{
		InstanceID:            inst.InstanceID,
		ImageID:               inst.ImageID,
		AmiLaunchIndex:        inst.LaunchIndex,
		InstanceType:          inst.InstanceType,
		Lifecycle:             inst.Lifecycle,
		InstanceState:         XMLInstanceState{Code: inst.State.Code, Name: inst.State.Name},
		PrivateIPAddress:      inst.PrivateIPAddress,
		IPAddress:             inst.PublicIPAddress,
		KeyName:               inst.KeyName,
		LaunchTime:            formatEC2Time(inst.LaunchTime),
		Placement:             XMLPlacement{AvailabilityZone: inst.AvailabilityZone, Tenancy: inst.Tenancy},
		SourceDestCheck:       !inst.SourceDestCheckDisabled,
		EbsOptimized:          inst.EbsOptimized,
		GroupSet:              XMLGroupSet{Items: groupSet},
		BlockDeviceMapping:    convertToXMLBlockDevices(inst.BlockDeviceMappings),
		PrivateDNSName:        inst.PrivateDNSName,
		DNSName:               inst.PublicDNSName,
		Architecture:          inst.Architecture,
		RootDeviceType:        rootDeviceEBS,
		RootDeviceName:        inst.RootDeviceName,
		VirtualizationType:    virtualizationHVM,
		Hypervisor:            hypervisorXen,
		EnaSupport:            instanceEnaSupport(inst),
		SriovNetSupport:       instanceSriovSupport(inst),
		SubnetID:              inst.SubnetID,
		VpcID:                 inst.VpcID,
		TagSet:                convertToXMLTagSet(inst.Tags),
		Monitoring:            XMLMonitor{State: monitoringState(inst)},
		HibernationOptions:    XMLConfigured{Configured: inst.HibernationConfigured},
		EnclaveOptions:        XMLEnabled{Enabled: inst.EnclaveEnabled},
		MetadataOptions:       convertToXMLMetadataOptions(&inst.Metadata),
		MaintenanceOptions:    XMLMaintenanceOptions{AutoRecovery: autoRecoveryDefault},
		PrivateDNSNameOptions: XMLPrivateDNSNameOptions{HostnameType: hostnameTypeIPName},
		CapacityReservation:   XMLCapacityReservation{CapacityReservationPreference: capacityReservationOpen},
	}

	if inst.CPUCoreCount > 0 {
		out.CPUOptions = &XMLCPUOptions{CoreCount: inst.CPUCoreCount, ThreadsPerCore: inst.CPUThreadsPerCore}
	}

	if inst.IamInstanceProfileARN != "" {
		out.IamInstanceProfile = &XMLIamInstanceProfile{
			Arn: inst.IamInstanceProfileARN,
			ID:  instanceProfileID(inst.IamInstanceProfileARN),
		}
	}

	return out
}

// convertToXMLMetadataOptions converts the metadata options of an instance.
func convertToXMLMetadataOptions(m *InstanceMetadata) XMLMetadataOptions {
	return XMLMetadataOptions{
		State:                   metadataStateApplied,
		HTTPTokens:              m.HTTPTokens,
		HTTPPutResponseHopLimit: m.HTTPPutResponseHops,
		HTTPEndpoint:            m.HTTPEndpoint,
		HTTPProtocolIPv6:        m.HTTPProtocolIPv6,
		InstanceMetadataTags:    m.InstanceMetadataTags,
	}
}

// monitoringState is the detailed monitoring state of an instance.
func monitoringState(inst *Instance) string {
	if inst.MonitoringEnabled {
		return monitoringEnabled
	}

	return monitoringDisabled
}

// instanceProfileID derives the stable unique ID of an instance profile from
// its ARN, in the shape IAM issues them.
func instanceProfileID(arn string) string {
	sum := sha256.Sum256([]byte(arn))

	return "AIPA" + strings.ToUpper(hex.EncodeToString(sum[:]))[:instanceProfileIDLength]
}

// convertToXMLBlockDevices converts the volumes attached to an instance to
// their wire form, or nil when none is attached.
func convertToXMLBlockDevices(mappings []InstanceBlockDeviceMapping) *XMLInstanceBlockDeviceSet {
	if len(mappings) == 0 {
		return nil
	}

	items := make([]XMLInstanceBlockDevice, 0, len(mappings))
	for _, bdm := range mappings {
		items = append(items, XMLInstanceBlockDevice{
			DeviceName: bdm.DeviceName,
			Ebs: XMLInstanceEbsDevice{
				VolumeID:            bdm.VolumeID,
				Status:              bdm.Status,
				AttachTime:          formatEC2Time(bdm.AttachTime),
				DeleteOnTermination: bdm.DeleteOnTermination,
			},
		})
	}

	return &XMLInstanceBlockDeviceSet{Items: items}
}

// convertToXMLInstanceStateChangeSet converts instance state changes to XML format.
func convertToXMLInstanceStateChangeSet(changes []InstanceStateChange) XMLInstanceStateChangeSet {
	items := make([]XMLInstanceStateChange, 0, len(changes))
	for _, c := range changes {
		items = append(items, XMLInstanceStateChange{
			InstanceID:    c.InstanceID,
			CurrentState:  XMLInstanceState{Code: c.CurrentState.Code, Name: c.CurrentState.Name},
			PreviousState: XMLInstanceState{Code: c.PreviousState.Code, Name: c.PreviousState.Name},
		})
	}

	return XMLInstanceStateChangeSet{Items: items}
}
