package ecs

import (
	"net/http"
	"slices"
	"time"
)

const (
	defaultListedDeployments = 20
	maxDescribedDeployments  = 20
)

// ListServiceDeploymentsRequest represents a ListServiceDeployments request.
type ListServiceDeploymentsRequest struct {
	Cluster    string          `json:"cluster,omitempty"`
	Service    string          `json:"service"`
	Status     []string        `json:"status,omitempty"`
	CreatedAt  *CreatedBetween `json:"createdAt,omitempty"`
	MaxResults int             `json:"maxResults,omitempty"`
	NextToken  string          `json:"nextToken,omitempty"`
}

// CreatedBetween filters by the time of creation.
type CreatedBetween struct {
	Before *Timestamp `json:"before,omitempty"`
	After  *Timestamp `json:"after,omitempty"`
}

// includes reports whether t is in the range. The times of a request have
// millisecond precision, so t is compared at that.
func (c *CreatedBetween) includes(t *Timestamp) bool {
	if c == nil {
		return true
	}

	created := t.Truncate(time.Millisecond)

	return (c.After == nil || !created.Before(c.After.Truncate(time.Millisecond))) &&
		(c.Before == nil || !created.After(c.Before.Time))
}

// ListServiceDeploymentsResponse represents a ListServiceDeployments response.
type ListServiceDeploymentsResponse struct {
	ServiceDeployments []ServiceDeploymentBrief `json:"serviceDeployments"`
	NextToken          string                   `json:"nextToken,omitempty"`
}

// ServiceDeploymentBrief is a deployment as a list reports it.
type ServiceDeploymentBrief struct {
	ServiceDeploymentArn     string     `json:"serviceDeploymentArn"`
	ServiceArn               string     `json:"serviceArn"`
	ClusterArn               string     `json:"clusterArn"`
	Status                   string     `json:"status"`
	CreatedAt                *Timestamp `json:"createdAt"`
	StartedAt                *Timestamp `json:"startedAt"`
	FinishedAt               *Timestamp `json:"finishedAt"`
	TargetServiceRevisionArn string     `json:"targetServiceRevisionArn"`
}

// DescribeServiceDeploymentsRequest represents a DescribeServiceDeployments
// request.
type DescribeServiceDeploymentsRequest struct {
	ServiceDeploymentArns []string `json:"serviceDeploymentArns"`
}

// DescribeServiceDeploymentsResponse represents a DescribeServiceDeployments
// response.
type DescribeServiceDeploymentsResponse struct {
	ServiceDeployments []ServiceDeployment `json:"serviceDeployments"`
	Failures           []Failure           `json:"failures"`
}

// ListServiceDeployments handles the ListServiceDeployments action.
func (s *Service) ListServiceDeployments(w http.ResponseWriter, r *http.Request) {
	var req ListServiceDeploymentsRequest
	if !readRequest(w, r, &req) {
		return
	}

	if req.Service == "" {
		writeECSError(w, errInvalidParameter, "Service is required", http.StatusBadRequest)

		return
	}

	history, err := s.storage.ListServiceDeployments(r.Context(), req.Cluster, req.Service)
	if err != nil {
		handleECSError(w, err)

		return
	}

	response, err := pageOfDeployments(history, &req)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, response)
}

// pageOfDeployments returns the page of the deployments that match the request,
// the token of which is the last ARN of the page before.
func pageOfDeployments(history []ServiceDeployment, req *ListServiceDeploymentsRequest) (*ListServiceDeploymentsResponse, error) {
	if req.MaxResults < 0 || req.MaxResults > maxListed {
		return nil, &Error{Code: errInvalidParameter, Message: "maxResults must be between 1 and 100"}
	}

	matched := slices.DeleteFunc(history, func(d ServiceDeployment) bool {
		return (len(req.Status) > 0 && !slices.Contains(req.Status, d.Status)) || !req.CreatedAt.includes(d.CreatedAt)
	})

	if req.NextToken != "" {
		i := slices.IndexFunc(matched, func(d ServiceDeployment) bool { return d.ServiceDeploymentArn == req.NextToken })
		if i < 0 {
			return nil, &Error{Code: errInvalidParameter, Message: "Invalid nextToken"}
		}

		matched = matched[i+1:]
	}

	size := defaultListedDeployments
	if req.MaxResults > 0 {
		size = req.MaxResults
	}

	response := &ListServiceDeploymentsResponse{ServiceDeployments: []ServiceDeploymentBrief{}}

	for i := range min(size, len(matched)) {
		d := &matched[i]
		response.ServiceDeployments = append(response.ServiceDeployments, ServiceDeploymentBrief{
			ServiceDeploymentArn: d.ServiceDeploymentArn, ServiceArn: d.ServiceArn, ClusterArn: d.ClusterArn,
			Status: d.Status, CreatedAt: d.CreatedAt, StartedAt: d.StartedAt, FinishedAt: d.FinishedAt,
			TargetServiceRevisionArn: d.TargetServiceRevision.Arn,
		})
	}

	if len(matched) > size {
		response.NextToken = matched[size-1].ServiceDeploymentArn
	}

	return response, nil
}

// DescribeServiceDeployments handles the DescribeServiceDeployments action.
func (s *Service) DescribeServiceDeployments(w http.ResponseWriter, r *http.Request) {
	var req DescribeServiceDeploymentsRequest
	if !readRequest(w, r, &req) {
		return
	}

	if len(req.ServiceDeploymentArns) == 0 || len(req.ServiceDeploymentArns) > maxDescribedDeployments {
		writeECSError(w, errInvalidParameter, "Specify between 1 and 20 service deployment ARNs", http.StatusBadRequest)

		return
	}

	deployments, failures := s.storage.DescribeServiceDeployments(r.Context(), req.ServiceDeploymentArns)

	writeJSONResponse(w, DescribeServiceDeploymentsResponse{ServiceDeployments: deployments, Failures: failures})
}
