package ec2

import "encoding/xml"

// XMLDescribeImagesResponse is the XML response for DescribeImages.
type XMLDescribeImagesResponse struct {
	XMLName   xml.Name    `xml:"DescribeImagesResponse"`
	Xmlns     string      `xml:"xmlns,attr"`
	RequestID string      `xml:"requestId"`
	ImagesSet XMLImageSet `xml:"imagesSet"`
	NextToken string      `xml:"nextToken,omitempty"`
}

// XMLImageSet wraps the per-image <item> list.
type XMLImageSet struct {
	Items []XMLImage `xml:"item"`
}

// XMLImage is one AMI on the wire.
type XMLImage struct {
	ImageID            string                 `xml:"imageId"`
	ImageLocation      string                 `xml:"imageLocation"`
	ImageState         string                 `xml:"imageState"`
	ImageOwnerID       string                 `xml:"imageOwnerId"`
	CreationDate       string                 `xml:"creationDate"`
	IsPublic           bool                   `xml:"isPublic"`
	Architecture       string                 `xml:"architecture"`
	ImageType          string                 `xml:"imageType"`
	Platform           string                 `xml:"platform,omitempty"`
	PlatformDetails    string                 `xml:"platformDetails"`
	UsageOperation     string                 `xml:"usageOperation"`
	ImageOwnerAlias    string                 `xml:"imageOwnerAlias,omitempty"`
	Name               string                 `xml:"name"`
	Description        string                 `xml:"description,omitempty"`
	RootDeviceType     string                 `xml:"rootDeviceType"`
	RootDeviceName     string                 `xml:"rootDeviceName"`
	BlockDeviceMapping XMLImageBlockDeviceSet `xml:"blockDeviceMapping"`
	VirtualizationType string                 `xml:"virtualizationType"`
	Hypervisor         string                 `xml:"hypervisor"`
	EnaSupport         bool                   `xml:"enaSupport"`
	SriovNetSupport    string                 `xml:"sriovNetSupport,omitempty"`
	BootMode           string                 `xml:"bootMode,omitempty"`
	TagSet             XMLTagSet              `xml:"tagSet"`
}

// XMLImageBlockDeviceSet wraps the per-mapping <item> list.
type XMLImageBlockDeviceSet struct {
	Items []XMLImageBlockDevice `xml:"item"`
}

// XMLImageBlockDevice is one block device mapping of an AMI.
type XMLImageBlockDevice struct {
	DeviceName string      `xml:"deviceName"`
	Ebs        XMLImageEbs `xml:"ebs"`
}

// XMLImageEbs describes the EBS volume of a block device mapping.
type XMLImageEbs struct {
	DeleteOnTermination bool   `xml:"deleteOnTermination"`
	SnapshotID          string `xml:"snapshotId"`
	VolumeSize          int    `xml:"volumeSize"`
	VolumeType          string `xml:"volumeType"`
	Encrypted           bool   `xml:"encrypted"`
}
