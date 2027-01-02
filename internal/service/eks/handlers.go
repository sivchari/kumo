package eks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
)

// Error codes.
const (
	errInvalidParameter    = "InvalidParameterException"
	errInvalidRequest      = "InvalidRequestException"
	errResourceNotFound    = "ResourceNotFoundException"
	errResourceInUse       = "ResourceInUseException"
	errInternalServerError = "InternalServerError"
)

// CreateCluster handles the CreateCluster operation.
func (s *Service) CreateCluster(w http.ResponseWriter, r *http.Request) {
	var req CreateClusterRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	if err := checkCreateCluster(&req); err != nil {
		handleError(w, err)

		return
	}

	if err := s.joinNetwork(r.Context(), &req); err != nil {
		handleError(w, err)

		return
	}

	cluster, err := s.storage.CreateCluster(r.Context(), &req)
	if err != nil {
		s.deleteSecurityGroup(r.Context(), req.clusterSecurityGroupID)
		handleError(w, err)

		return
	}

	// A retried create keeps the group the first one made.
	if cluster.replayed {
		s.deleteSecurityGroup(r.Context(), req.clusterSecurityGroupID)
	}

	writeJSON(w, &CreateClusterResponse{Cluster: cluster})
}

// DeleteCluster handles the DeleteCluster operation.
func (s *Service) DeleteCluster(w http.ResponseWriter, r *http.Request) {
	cluster, err := s.storage.DeleteCluster(r.Context(), r.PathValue("name"))
	if err != nil {
		handleError(w, err)

		return
	}

	if vpc := cluster.ResourcesVpcConfig; vpc != nil {
		s.deleteSecurityGroup(r.Context(), vpc.ClusterSecurityGroupID)
	}

	writeJSON(w, &DeleteClusterResponse{Cluster: cluster})
}

// DescribeCluster handles the DescribeCluster operation.
func (s *Service) DescribeCluster(w http.ResponseWriter, r *http.Request) {
	cluster, err := s.storage.DescribeCluster(r.Context(), r.PathValue("name"))
	if err != nil {
		handleError(w, err)

		return
	}

	writeJSON(w, &DescribeClusterResponse{Cluster: cluster})
}

// ListClusters handles the ListClusters operation.
func (s *Service) ListClusters(w http.ResponseWriter, r *http.Request) {
	maxResults, err := pageSize(r.URL.Query().Get("maxResults"))
	if err != nil {
		handleError(w, err)

		return
	}

	nextToken := r.URL.Query().Get("nextToken")

	clusters, next, err := s.storage.ListClusters(r.Context(), maxResults, nextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &ListClustersResponse{
		Clusters: clusters,
	}
	if next != "" {
		resp.NextToken = &next
	}

	writeJSON(w, resp)
}

// CreateNodegroup handles the CreateNodegroup operation.
func (s *Service) CreateNodegroup(w http.ResponseWriter, r *http.Request) {
	var req CreateNodegroupRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, errInvalidParameter, "Invalid request body", http.StatusBadRequest)

		return
	}

	req.ClusterName = r.PathValue("name")

	nodegroup, err := s.createNodegroup(r.Context(), &req)
	if err != nil {
		handleError(w, err)

		return
	}

	writeJSON(w, &CreateNodegroupResponse{Nodegroup: nodegroup})
}

// createNodegroup checks the request against the cluster, EC2 and Auto
// Scaling, stores the node group and creates its nodes.
func (s *Service) createNodegroup(ctx context.Context, req *CreateNodegroupRequest) (*Nodegroup, error) {
	if err := checkCreateNodegroup(req); err != nil {
		return nil, err
	}

	cluster, err := s.storage.DescribeCluster(ctx, req.ClusterName)
	if err != nil {
		return nil, fmt.Errorf("failed to read the cluster: %w", err)
	}

	if req.Version != "" && req.Version != cluster.Version {
		return nil, invalid("The version of a node group can only be that of its cluster, %s", cluster.Version)
	}

	if err := s.checkNodeNetwork(ctx, req, cluster); err != nil {
		return nil, err
	}

	if err := s.useLaunchTemplate(ctx, req); err != nil {
		return nil, err
	}

	if s.compute != nil {
		req.autoScalingGroup = newGroupName(req.NodegroupName)
	}

	nodegroup, err := s.storage.CreateNodegroup(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("failed to create the node group: %w", err)
	}

	if nodegroup.replayed || s.compute == nil {
		return nodegroup, nil
	}

	if err := s.createNodes(ctx, nodegroup, cluster); err != nil {
		_, deleteErr := s.storage.DeleteNodegroup(ctx, req.ClusterName, req.NodegroupName)

		return nil, errors.Join(err, deleteErr)
	}

	return nodegroup, nil
}

// DeleteNodegroup handles the DeleteNodegroup operation.
func (s *Service) DeleteNodegroup(w http.ResponseWriter, r *http.Request) {
	nodegroup, err := s.storage.DeleteNodegroup(r.Context(), r.PathValue("name"), r.PathValue("nodegroupName"))
	if err != nil {
		handleError(w, err)

		return
	}

	s.deleteNodes(r.Context(), nodegroup)

	writeJSON(w, &DeleteNodegroupResponse{Nodegroup: nodegroup})
}

// DescribeNodegroup handles the DescribeNodegroup operation.
func (s *Service) DescribeNodegroup(w http.ResponseWriter, r *http.Request) {
	nodegroup, err := s.storage.DescribeNodegroup(r.Context(), r.PathValue("name"), r.PathValue("nodegroupName"))
	if err != nil {
		handleError(w, err)

		return
	}

	writeJSON(w, &DescribeNodegroupResponse{Nodegroup: nodegroup})
}

// ListNodegroups handles the ListNodegroups operation.
func (s *Service) ListNodegroups(w http.ResponseWriter, r *http.Request) {
	maxResults, err := pageSize(r.URL.Query().Get("maxResults"))
	if err != nil {
		handleError(w, err)

		return
	}

	nextToken := r.URL.Query().Get("nextToken")

	nodegroups, next, err := s.storage.ListNodegroups(r.Context(), r.PathValue("name"), maxResults, nextToken)
	if err != nil {
		handleError(w, err)

		return
	}

	resp := &ListNodegroupsResponse{
		Nodegroups: nodegroups,
	}
	if next != "" {
		resp.NextToken = &next
	}

	writeJSON(w, resp)
}

// writeJSON writes a JSON response.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)

	if err := json.NewEncoder(w).Encode(v); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

// writeError writes an error response.
func writeError(w http.ResponseWriter, code, message string, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)

	errResp := struct {
		Message string `json:"message"`
		Code    string `json:"code"`
	}{
		Message: message,
		Code:    code,
	}

	_ = json.NewEncoder(w).Encode(errResp)
}

// handleError handles EKS errors and writes the appropriate response.
func handleError(w http.ResponseWriter, err error) {
	var eksErr *Error
	if errors.As(err, &eksErr) {
		status := http.StatusBadRequest

		switch eksErr.Code {
		case errResourceNotFound:
			status = http.StatusNotFound
		case errResourceInUse:
			status = http.StatusConflict
		}

		writeError(w, eksErr.Code, eksErr.Message, status)

		return
	}

	writeError(w, errInternalServerError, "Internal server error", http.StatusInternalServerError)
}
