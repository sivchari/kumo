package rdsapi

import (
	"encoding/xml"
	"net/http"

	"github.com/google/uuid"
)

// CodeGlobalClusterNotFound is the error code for a global cluster that does
// not exist.
const CodeGlobalClusterNotFound = "GlobalClusterNotFoundFault"

// DescribeGlobalClusters answers DescribeGlobalClusters with the response to
// write as XML. kumo has no global clusters, so the list is empty and no
// identifier names one. Terraform asks for the list when it reads a cluster.
func DescribeGlobalClusters(r *http.Request, xmlns string) (any, error) {
	var req struct{ GlobalClusterIdentifier string }
	if err := ReadQueryRequest(r, &req); err != nil {
		return nil, codedError(codeInvalidParameterValue, "Failed to parse request body")
	}

	if req.GlobalClusterIdentifier != "" {
		return nil, codedError(CodeGlobalClusterNotFound, "Global cluster not found: "+req.GlobalClusterIdentifier)
	}

	return describeGlobalClustersResponse{Xmlns: xmlns, RequestID: uuid.New().String()}, nil
}

type describeGlobalClustersResponse struct {
	XMLName xml.Name `xml:"DescribeGlobalClustersResponse"`
	Xmlns   string   `xml:"xmlns,attr"`
	// The list is written even though it is empty, so that the lists of several
	// services can be merged.
	GlobalClusters struct{} `xml:"DescribeGlobalClustersResult>GlobalClusters"`
	RequestID      string   `xml:"ResponseMetadata>RequestId"`
}
