package ec2

import "encoding/xml"

// XMLLaunchTemplate is a launch template in XML format.
type XMLLaunchTemplate struct {
	CreateTime           string     `xml:"createTime"`
	CreatedBy            string     `xml:"createdBy"`
	DefaultVersionNumber int64      `xml:"defaultVersionNumber"`
	LatestVersionNumber  int64      `xml:"latestVersionNumber"`
	LaunchTemplateID     string     `xml:"launchTemplateId"`
	LaunchTemplateName   string     `xml:"launchTemplateName"`
	TagSet               *XMLTagSet `xml:"tagSet,omitempty"`
}

// XMLLaunchTemplateResponse is the XML response for CreateLaunchTemplate,
// ModifyLaunchTemplate and DeleteLaunchTemplate.
type XMLLaunchTemplateResponse struct {
	XMLName        xml.Name
	Xmlns          string            `xml:"xmlns,attr"`
	RequestID      string            `xml:"requestId"`
	LaunchTemplate XMLLaunchTemplate `xml:"launchTemplate"`
}

// XMLDescribeLaunchTemplatesResponse is the XML response for
// DescribeLaunchTemplates.
type XMLDescribeLaunchTemplatesResponse struct {
	XMLName         xml.Name            `xml:"DescribeLaunchTemplatesResponse"`
	Xmlns           string              `xml:"xmlns,attr"`
	RequestID       string              `xml:"requestId"`
	LaunchTemplates []XMLLaunchTemplate `xml:"launchTemplates>item"`
	NextToken       string              `xml:"nextToken,omitempty"`
}

// XMLLaunchTemplateVersion is a launch template version in XML format.
type XMLLaunchTemplateVersion struct {
	CreateTime         string        `xml:"createTime"`
	CreatedBy          string        `xml:"createdBy"`
	DefaultVersion     bool          `xml:"defaultVersion"`
	LaunchTemplateData launchDataXML `xml:"launchTemplateData"`
	LaunchTemplateID   string        `xml:"launchTemplateId"`
	LaunchTemplateName string        `xml:"launchTemplateName"`
	VersionDescription string        `xml:"versionDescription,omitempty"`
	VersionNumber      int64         `xml:"versionNumber"`
}

// XMLCreateLaunchTemplateVersionResponse is the XML response for
// CreateLaunchTemplateVersion.
type XMLCreateLaunchTemplateVersionResponse struct {
	XMLName               xml.Name                 `xml:"CreateLaunchTemplateVersionResponse"`
	Xmlns                 string                   `xml:"xmlns,attr"`
	RequestID             string                   `xml:"requestId"`
	LaunchTemplateVersion XMLLaunchTemplateVersion `xml:"launchTemplateVersion"`
}

// XMLDescribeLaunchTemplateVersionsResponse is the XML response for
// DescribeLaunchTemplateVersions.
type XMLDescribeLaunchTemplateVersionsResponse struct {
	XMLName   xml.Name                   `xml:"DescribeLaunchTemplateVersionsResponse"`
	Xmlns     string                     `xml:"xmlns,attr"`
	RequestID string                     `xml:"requestId"`
	Versions  []XMLLaunchTemplateVersion `xml:"launchTemplateVersionSet>item"`
	NextToken string                     `xml:"nextToken,omitempty"`
}

// XMLDeletedLaunchTemplateVersion is a version DeleteLaunchTemplateVersions
// reports, with the error when it could not be deleted.
type XMLDeletedLaunchTemplateVersion struct {
	LaunchTemplateID   string                  `xml:"launchTemplateId"`
	LaunchTemplateName string                  `xml:"launchTemplateName"`
	ResponseError      *XMLLaunchTemplateError `xml:"responseError,omitempty"`
	VersionNumber      int64                   `xml:"versionNumber"`
}

// XMLLaunchTemplateError is why a launch template version was not deleted.
type XMLLaunchTemplateError struct {
	Code    string `xml:"code"`
	Message string `xml:"message"`
}

// XMLDeleteLaunchTemplateVersionsResponse is the XML response for
// DeleteLaunchTemplateVersions.
type XMLDeleteLaunchTemplateVersionsResponse struct {
	XMLName      xml.Name                          `xml:"DeleteLaunchTemplateVersionsResponse"`
	Xmlns        string                            `xml:"xmlns,attr"`
	RequestID    string                            `xml:"requestId"`
	Successful   []XMLDeletedLaunchTemplateVersion `xml:"successfullyDeletedLaunchTemplateVersionSet>item"`
	Unsuccessful []XMLDeletedLaunchTemplateVersion `xml:"unsuccessfullyDeletedLaunchTemplateVersionSet>item"`
}
