package ec2

import (
	"encoding/xml"
	"time"
)

// Volume is an EBS volume.
type Volume struct {
	VolumeID         string
	AvailabilityZone string
	State            string
	VolumeType       string
	// SnapshotID is empty for a volume created without a snapshot.
	SnapshotID string
	KmsKeyID   string
	Size       int
	// Iops and Throughput are zero for a volume type that does not provision them.
	Iops               int
	Throughput         int
	Encrypted          bool
	MultiAttachEnabled bool
	CreateTime         time.Time
	Attachments        []VolumeAttachment
	Tags               []Tag
}

// VolumeAttachment is the attachment of a volume to an instance.
type VolumeAttachment struct {
	VolumeID            string
	InstanceID          string
	Device              string
	State               string
	AttachTime          time.Time
	DeleteOnTermination bool
}

// CreateVolumeRequest is the parsed CreateVolume request. A nil pointer means
// the request did not set the parameter.
type CreateVolumeRequest struct {
	AvailabilityZone   string
	Size               *int
	SnapshotID         string
	VolumeType         string
	Iops               *int
	Throughput         *int
	Encrypted          *bool
	KmsKeyID           string
	MultiAttachEnabled *bool
	Tags               []Tag
	// Region is the region of the request, and the server's when empty.
	Region string
}

// InstanceBlockDeviceMapping is a volume attached to an instance as reported
// by DescribeInstances. It is derived from the volumes and not persisted.
type InstanceBlockDeviceMapping struct {
	DeviceName          string
	VolumeID            string
	Status              string
	AttachTime          time.Time
	DeleteOnTermination bool
}

// XMLCreateVolumeResponse is the XML response for CreateVolume.
type XMLCreateVolumeResponse struct {
	XMLName xml.Name `xml:"CreateVolumeResponse"`
	Xmlns   string   `xml:"xmlns,attr"`
	XMLVolume
}

// XMLDeleteVolumeResponse is the XML response for DeleteVolume.
type XMLDeleteVolumeResponse struct {
	XMLName   xml.Name `xml:"DeleteVolumeResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeVolumesResponse is the XML response for DescribeVolumes.
type XMLDescribeVolumesResponse struct {
	XMLName   xml.Name     `xml:"DescribeVolumesResponse"`
	Xmlns     string       `xml:"xmlns,attr"`
	RequestID string       `xml:"requestId"`
	VolumeSet XMLVolumeSet `xml:"volumeSet"`
	NextToken string       `xml:"nextToken,omitempty"`
}

// XMLVolumeSet wraps the volume members.
type XMLVolumeSet struct {
	Items []XMLVolumeItem `xml:"item"`
}

// XMLVolumeItem is a volume as a member of a set; it carries the same members
// as the CreateVolume response, which is a volume at the top level.
type XMLVolumeItem struct {
	XMLVolume
}

// XMLVolume is the description of a volume.
type XMLVolume struct {
	RequestID          string                 `xml:"requestId,omitempty"`
	VolumeID           string                 `xml:"volumeId"`
	Size               int                    `xml:"size"`
	SnapshotID         string                 `xml:"snapshotId"`
	AvailabilityZone   string                 `xml:"availabilityZone"`
	Status             string                 `xml:"status"`
	CreateTime         string                 `xml:"createTime"`
	AttachmentSet      XMLVolumeAttachmentSet `xml:"attachmentSet"`
	TagSet             XMLTagSet              `xml:"tagSet"`
	VolumeType         string                 `xml:"volumeType"`
	Iops               int                    `xml:"iops,omitempty"`
	Throughput         int                    `xml:"throughput,omitempty"`
	Encrypted          bool                   `xml:"encrypted"`
	KmsKeyID           string                 `xml:"kmsKeyId,omitempty"`
	MultiAttachEnabled bool                   `xml:"multiAttachEnabled"`
}

// XMLVolumeAttachmentSet wraps the volume attachment members.
type XMLVolumeAttachmentSet struct {
	Items []XMLVolumeAttachment `xml:"item"`
}

// XMLVolumeAttachment is the attachment of a volume to an instance.
type XMLVolumeAttachment struct {
	VolumeID            string `xml:"volumeId"`
	InstanceID          string `xml:"instanceId"`
	Device              string `xml:"device"`
	Status              string `xml:"status"`
	AttachTime          string `xml:"attachTime"`
	DeleteOnTermination bool   `xml:"deleteOnTermination"`
}

// XMLAttachVolumeResponse is the XML response for AttachVolume.
type XMLAttachVolumeResponse struct {
	XMLName   xml.Name `xml:"AttachVolumeResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	XMLVolumeAttachment
}

// XMLDetachVolumeResponse is the XML response for DetachVolume.
type XMLDetachVolumeResponse struct {
	XMLName   xml.Name `xml:"DetachVolumeResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	XMLVolumeAttachment
}

// XMLInstanceBlockDeviceSet wraps the block device mapping members of an instance.
type XMLInstanceBlockDeviceSet struct {
	Items []XMLInstanceBlockDevice `xml:"item"`
}

// XMLInstanceBlockDevice is a volume attached to an instance.
type XMLInstanceBlockDevice struct {
	DeviceName string               `xml:"deviceName"`
	Ebs        XMLInstanceEbsDevice `xml:"ebs"`
}

// XMLInstanceEbsDevice describes the EBS volume of a block device mapping.
type XMLInstanceEbsDevice struct {
	VolumeID            string `xml:"volumeId"`
	Status              string `xml:"status"`
	AttachTime          string `xml:"attachTime"`
	DeleteOnTermination bool   `xml:"deleteOnTermination"`
}
