package ec2

import (
	"encoding/xml"
	"time"
)

// Snapshot is a point-in-time copy of an EBS volume.
type Snapshot struct {
	SnapshotID  string
	VolumeID    string
	State       string
	OwnerID     string
	Description string
	KmsKeyID    string
	VolumeSize  int
	Encrypted   bool
	StartTime   time.Time
	Tags        []Tag
}

// CreateSnapshotRequest is the parsed CreateSnapshot request.
type CreateSnapshotRequest struct {
	VolumeID    string
	Description string
	Tags        []Tag
}

// DescribeSnapshotsRequest is the parsed DescribeSnapshots request, minus the
// filters and the page, which the handler applies.
type DescribeSnapshotsRequest struct {
	SnapshotIDs  []string
	Owners       []string
	RestorableBy []string
}

// XMLCreateSnapshotResponse is the XML response for CreateSnapshot.
type XMLCreateSnapshotResponse struct {
	XMLName xml.Name `xml:"CreateSnapshotResponse"`
	Xmlns   string   `xml:"xmlns,attr"`
	XMLSnapshot
}

// XMLDeleteSnapshotResponse is the XML response for DeleteSnapshot.
type XMLDeleteSnapshotResponse struct {
	XMLName   xml.Name `xml:"DeleteSnapshotResponse"`
	Xmlns     string   `xml:"xmlns,attr"`
	RequestID string   `xml:"requestId"`
	Return    bool     `xml:"return"`
}

// XMLDescribeSnapshotsResponse is the XML response for DescribeSnapshots.
type XMLDescribeSnapshotsResponse struct {
	XMLName     xml.Name       `xml:"DescribeSnapshotsResponse"`
	Xmlns       string         `xml:"xmlns,attr"`
	RequestID   string         `xml:"requestId"`
	SnapshotSet XMLSnapshotSet `xml:"snapshotSet"`
	NextToken   string         `xml:"nextToken,omitempty"`
}

// XMLSnapshotSet wraps the snapshot members.
type XMLSnapshotSet struct {
	Items []XMLSnapshotItem `xml:"item"`
}

// XMLSnapshotItem is a snapshot as a member of a set; it carries the same
// members as the CreateSnapshot response, which is a snapshot at the top level.
type XMLSnapshotItem struct {
	XMLSnapshot
}

// XMLSnapshot is the description of a snapshot.
type XMLSnapshot struct {
	RequestID   string    `xml:"requestId,omitempty"`
	SnapshotID  string    `xml:"snapshotId"`
	VolumeID    string    `xml:"volumeId"`
	Status      string    `xml:"status"`
	StartTime   string    `xml:"startTime"`
	Progress    string    `xml:"progress"`
	OwnerID     string    `xml:"ownerId"`
	Description string    `xml:"description"`
	VolumeSize  int       `xml:"volumeSize"`
	Encrypted   bool      `xml:"encrypted"`
	KmsKeyID    string    `xml:"kmsKeyId,omitempty"`
	TagSet      XMLTagSet `xml:"tagSet"`
	StorageTier string    `xml:"storageTier"`
}
