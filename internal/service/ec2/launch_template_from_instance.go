package ec2

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/google/uuid"
)

// XMLGetLaunchTemplateDataResponse is the XML response for
// GetLaunchTemplateData.
type XMLGetLaunchTemplateDataResponse struct {
	XMLName            xml.Name      `xml:"GetLaunchTemplateDataResponse"`
	Xmlns              string        `xml:"xmlns,attr"`
	RequestID          string        `xml:"requestId"`
	LaunchTemplateData launchDataXML `xml:"launchTemplateData"`
}

// setParam sets a launch parameter the instance has a value for.
func setParam(data url.Values, key, value string) {
	if value != "" {
		data.Set(key, value)
	}
}

// instanceLaunchData returns what kumo holds of an instance as launch template
// data. Anything a launch does not keep is absent.
func instanceLaunchData(inst *Instance) url.Values {
	data := url.Values{}

	setParam(data, "ImageId", inst.ImageID)
	setParam(data, "InstanceType", inst.InstanceType)
	setParam(data, "KeyName", inst.KeyName)
	setParam(data, launchDataUserData, inst.UserData)
	setParam(data, "IamInstanceProfile.Arn", inst.IamInstanceProfileARN)
	setParam(data, "InstanceInitiatedShutdownBehavior", inst.ShutdownBehavior)
	setParam(data, "CreditSpecification.CpuCredits", inst.CPUCredits)
	setParam(data, "Placement.AvailabilityZone", inst.AvailabilityZone)
	setParam(data, "Placement.Tenancy", inst.Tenancy)

	if inst.Lifecycle == instanceLifecycleSpot {
		data.Set(paramMarketType, instanceLifecycleSpot)
	}

	data.Set("DisableApiStop", strconv.FormatBool(inst.DisableAPIStop))
	data.Set("DisableApiTermination", strconv.FormatBool(inst.DisableAPITermination))
	data.Set("EbsOptimized", strconv.FormatBool(inst.EbsOptimized))
	data.Set("Monitoring.Enabled", strconv.FormatBool(inst.MonitoringEnabled))
	data.Set("EnclaveOptions.Enabled", strconv.FormatBool(inst.EnclaveEnabled))
	data.Set("HibernationOptions.Configured", strconv.FormatBool(inst.HibernationConfigured))

	if inst.CPUCoreCount > 0 {
		data.Set("CpuOptions.CoreCount", strconv.Itoa(inst.CPUCoreCount))
		data.Set("CpuOptions.ThreadsPerCore", strconv.Itoa(inst.CPUThreadsPerCore))
	}

	data.Set("MetadataOptions.HttpEndpoint", inst.Metadata.HTTPEndpoint)
	data.Set("MetadataOptions.HttpProtocolIpv6", inst.Metadata.HTTPProtocolIPv6)
	data.Set("MetadataOptions.HttpPutResponseHopLimit", strconv.Itoa(inst.Metadata.HTTPPutResponseHops))
	data.Set("MetadataOptions.HttpTokens", inst.Metadata.HTTPTokens)
	data.Set("MetadataOptions.InstanceMetadataTags", inst.Metadata.InstanceMetadataTags)

	for i, mapping := range inst.BlockDeviceMappings {
		prefix := fmt.Sprintf("%s.%d.", launchDataMappings, i+1)
		data.Set(prefix+"DeviceName", mapping.DeviceName)
		data.Set(prefix+"Ebs.DeleteOnTermination", strconv.FormatBool(mapping.DeleteOnTermination))
	}

	setInstanceNetwork(data, inst)

	return data
}

// setInstanceNetwork describes the network of an instance: its primary
// interface in a subnet, else its security groups.
func setInstanceNetwork(data url.Values, inst *Instance) {
	prefix := ""

	if inst.SubnetID != "" {
		prefix = paramInterface + ".1."

		data.Set(prefix+paramDeviceIndex, "0")
		data.Set(prefix+"SubnetId", inst.SubnetID)
		setParam(data, prefix+"PrivateIpAddress", inst.PrivateIPAddress)
	}

	for i, group := range inst.SecurityGroups {
		data.Set(fmt.Sprintf("%s%s.%d", prefix, paramSecurityGroupID, i+1), group.GroupID)
	}
}

// GetLaunchTemplateData handles the GetLaunchTemplateData action.
func (s *Service) GetLaunchTemplateData(w http.ResponseWriter, r *http.Request) {
	if !decodeEC2Form(w, r) {
		return
	}

	id := r.Form.Get("InstanceId")
	if !requireEC2Parameter(w, id == "", "InstanceId") {
		return
	}

	reservations, err := s.storage.DescribeInstances(r.Context(), []string{id})
	if err != nil {
		handleError(w, err)

		return
	}

	writeEC2XMLResponse(w, XMLGetLaunchTemplateDataResponse{
		Xmlns:              ec2XMLNS,
		RequestID:          uuid.New().String(),
		LaunchTemplateData: launchDataXML{values: instanceLaunchData(reservations[0].Instances[0])},
	})
}
