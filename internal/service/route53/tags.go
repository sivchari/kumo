package route53

import (
	"encoding/xml"
	"net/http"
)

// The types of resources that take tags.
const (
	resourceHostedZone        = "hostedzone"
	resourceHealthCheck       = "healthcheck"
	resourceHealthCheckSource = "healthchecksource"
)

const (
	// maxTags is the most tags a resource has, and the most a request adds or
	// removes.
	maxTags = 10
	// maxTaggedResources is the most resources ListTagsForResources takes.
	maxTaggedResources = 10
)

// The errors of tags of health checks.
var (
	errNoSuchHealthCheck = &apiError{
		http.StatusNotFound, "NoSuchHealthCheck", "No health check exists with the specified ID.",
	}
	errNoSuchHealthCheckSource = &apiError{
		http.StatusNotFound, "NoSuchHealthCheckSource", "No health check source exists with the specified ID.",
	}
)

// ListTagsForResourcesRequest is the body of ListTagsForResources.
type ListTagsForResourcesRequest struct {
	XMLName     xml.Name `xml:"ListTagsForResourcesRequest"`
	ResourceIDs []string `xml:"ResourceIds>ResourceId"`
}

// ListTagsForResourcesResponse is the response of ListTagsForResources.
type ListTagsForResourcesResponse struct {
	XMLName         xml.Name         `xml:"ListTagsForResourcesResponse"`
	XMLNS           string           `xml:"xmlns,attr"`
	ResourceTagSets []ResourceTagSet `xml:"ResourceTagSets>ResourceTagSet"`
}

// ListTagsForResources handles the ListTagsForResources API, which takes up to
// ten resources of one type.
func (s *Service) ListTagsForResources(w http.ResponseWriter, r *http.Request) {
	var req ListTagsForResourcesRequest
	if !readXMLBody(w, r, &req) {
		return
	}

	if len(req.ResourceIDs) == 0 || len(req.ResourceIDs) > maxTaggedResources {
		writeZoneError(w, invalidInput("ResourceIds takes 1 to %d IDs", maxTaggedResources))

		return
	}

	resourceType := r.PathValue("type")
	resp := ListTagsForResourcesResponse{XMLNS: xmlns}

	for _, id := range req.ResourceIDs {
		tags, err := s.storage.ListTagsForResource(resourceType, id)
		if err != nil {
			writeZoneError(w, err)

			return
		}

		resp.ResourceTagSets = append(resp.ResourceTagSets, ResourceTagSet{
			ResourceType: resourceType,
			ResourceID:   id,
			Tags:         TagList{Tag: tags},
		})
	}

	writeXMLResponse(w, http.StatusOK, resp)
}
