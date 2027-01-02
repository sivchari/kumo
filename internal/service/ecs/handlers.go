// Package ecs implements the Amazon ECS service emulator.
package ecs

import (
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// DispatchAction routes the request to the appropriate handler based on X-Amz-Target header.
// This method implements the JSONProtocolService interface.
func (s *Service) DispatchAction(w http.ResponseWriter, r *http.Request) {
	target := r.Header.Get("X-Amz-Target")
	action := strings.TrimPrefix(target, "AmazonEC2ContainerServiceV20141113.")

	handler, ok := s.actions()[action]
	if !ok {
		writeECSError(w, "UnknownOperationException", "The action "+action+" is not valid", http.StatusBadRequest)

		return
	}

	handler(w, r)
}

// actions returns the handlers by the name of their action.
func (s *Service) actions() map[string]http.HandlerFunc {
	return map[string]http.HandlerFunc{
		"PutAccountSetting":           s.PutAccountSetting,
		"PutAccountSettingDefault":    s.PutAccountSettingDefault,
		"DeleteAccountSetting":        s.DeleteAccountSetting,
		"ListAccountSettings":         s.ListAccountSettings,
		"CreateCluster":               s.CreateCluster,
		"DeleteCluster":               s.DeleteCluster,
		"DescribeClusters":            s.DescribeClusters,
		"ListClusters":                s.ListClusters,
		"UpdateCluster":               s.UpdateCluster,
		"UpdateClusterSettings":       s.UpdateCluster,
		"PutClusterCapacityProviders": s.PutClusterCapacityProviders,
		"RegisterTaskDefinition":      s.RegisterTaskDefinition,
		"DeregisterTaskDefinition":    s.DeregisterTaskDefinition,
		"DescribeTaskDefinition":      s.DescribeTaskDefinition,
		"DeleteTaskDefinitions":       s.DeleteTaskDefinitions,
		"ListTaskDefinitions":         s.ListTaskDefinitions,
		"ListTaskDefinitionFamilies":  s.ListTaskDefinitionFamilies,
		"RunTask":                     s.RunTask,
		"StopTask":                    s.StopTask,
		"DescribeTasks":               s.DescribeTasks,
		"ListServiceDeployments":      s.ListServiceDeployments,
		"DescribeServiceDeployments":  s.DescribeServiceDeployments,
		"TagResource":                 s.TagResource,
		"UntagResource":               s.UntagResource,
		"ListTagsForResource":         s.ListTagsForResource,
		"CreateService":               s.CreateService,
		"DeleteService":               s.DeleteService,
		"UpdateService":               s.UpdateService,
		"DescribeServices":            s.DescribeServices,
		"ListServices":                s.ListServices,
		"ListTasks":                   s.ListTasks,
	}
}

// CreateCluster handles the CreateCluster action.
func (s *Service) CreateCluster(w http.ResponseWriter, r *http.Request) {
	var req CreateClusterRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if err := req.validate(); err != nil {
		handleECSError(w, err)

		return
	}

	cluster, err := s.storage.CreateCluster(r.Context(), &req)
	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, CreateClusterResponse{
		Cluster: cluster,
	})
}

// DeleteCluster handles the DeleteCluster action.
func (s *Service) DeleteCluster(w http.ResponseWriter, r *http.Request) {
	var req DeleteClusterRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.Cluster == "" {
		writeECSError(w, "InvalidParameterException", "Cluster is required", http.StatusBadRequest)

		return
	}

	cluster, err := s.storage.DeleteCluster(r.Context(), req.Cluster)
	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, DeleteClusterResponse{
		Cluster: cluster,
	})
}

// DescribeClusters handles the DescribeClusters action.
func (s *Service) DescribeClusters(w http.ResponseWriter, r *http.Request) {
	var req DescribeClustersRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	clusters, failures, err := s.storage.DescribeClusters(r.Context(), req.Clusters)
	if err != nil {
		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	for i := range clusters {
		clusters[i].onlyIncluded(req.Include)
	}

	writeJSONResponse(w, DescribeClustersResponse{
		Clusters: clusters,
		Failures: failures,
	})
}

// ListClusters handles the ListClusters action.
func (s *Service) ListClusters(w http.ResponseWriter, r *http.Request) {
	var req ListClustersRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	clusterArns, _, err := s.storage.ListClusters(r.Context(), req.MaxResults, req.NextToken)
	if err != nil {
		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	slices.Sort(clusterArns)

	page, next, err := pageOfArns(clusterArns, req.MaxResults, req.NextToken, maxListed)
	if err != nil {
		handleECSError(w, err)

		return
	}

	writeJSONResponse(w, ListClustersResponse{
		ClusterArns: page,
		NextToken:   next,
	})
}

// RegisterTaskDefinition handles the RegisterTaskDefinition action.
func (s *Service) RegisterTaskDefinition(w http.ResponseWriter, r *http.Request) {
	var req RegisterTaskDefinitionRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.Family == "" {
		writeECSError(w, "InvalidParameterException", "Family is required", http.StatusBadRequest)

		return
	}

	if len(req.ContainerDefinitions) == 0 {
		writeECSError(w, "InvalidParameterException", "ContainerDefinitions are required", http.StatusBadRequest)

		return
	}

	if err := checkTags(req.Tags); err != nil {
		handleECSError(w, err)

		return
	}

	taskDef, err := s.storage.RegisterTaskDefinition(r.Context(), &req)
	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, RegisterTaskDefinitionResponse{
		TaskDefinition: taskDef.reported(),
		Tags:           taskDef.Tags,
	})
}

// DeregisterTaskDefinition handles the DeregisterTaskDefinition action.
func (s *Service) DeregisterTaskDefinition(w http.ResponseWriter, r *http.Request) {
	var req DeregisterTaskDefinitionRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.TaskDefinition == "" {
		writeECSError(w, "InvalidParameterException", "TaskDefinition is required", http.StatusBadRequest)

		return
	}

	taskDef, err := s.storage.DeregisterTaskDefinition(r.Context(), req.TaskDefinition)
	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, DeregisterTaskDefinitionResponse{
		TaskDefinition: taskDef.reported(),
	})
}

// RunTask handles the RunTask action.
func (s *Service) RunTask(w http.ResponseWriter, r *http.Request) {
	var req RunTaskRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.TaskDefinition == "" {
		writeECSError(w, "InvalidParameterException", "TaskDefinition is required", http.StatusBadRequest)

		return
	}

	if err := req.validate(); err != nil {
		handleECSError(w, err)

		return
	}

	// The addresses of tasks are handed out one request at a time.
	s.scheduling.Lock()
	defer s.scheduling.Unlock()

	tasks, failures, err := s.runTasks(r.Context(), &req)
	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, RunTaskResponse{
		Tasks:    tasks,
		Failures: failures,
	})
}

// StopTask handles the StopTask action.
func (s *Service) StopTask(w http.ResponseWriter, r *http.Request) {
	var req StopTaskRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.Task == "" {
		writeECSError(w, "InvalidParameterException", "Task is required", http.StatusBadRequest)

		return
	}

	s.scheduling.Lock()
	defer s.scheduling.Unlock()

	task, err := s.storage.StopTask(r.Context(), req.Cluster, req.Task, req.Reason)
	if err == nil {
		// A service starts another in place of the one that stopped.
		err = s.rescheduleOwner(r, task.TaskArn)
	}

	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, StopTaskResponse{
		Task: task,
	})
}

// DescribeTasks handles the DescribeTasks action.
func (s *Service) DescribeTasks(w http.ResponseWriter, r *http.Request) {
	var req DescribeTasksRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if len(req.Tasks) == 0 {
		writeECSError(w, "InvalidParameterException", "Tasks are required", http.StatusBadRequest)

		return
	}

	tasks, failures, err := s.storage.DescribeTasks(r.Context(), req.Cluster, req.Tasks)
	if err != nil {
		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	if !slices.Contains(req.Include, includeTags) {
		for i := range tasks {
			tasks[i].Tags = nil
		}
	}

	writeJSONResponse(w, DescribeTasksResponse{
		Tasks:    tasks,
		Failures: failures,
	})
}

// CreateService handles the CreateService action.
func (s *Service) CreateService(w http.ResponseWriter, r *http.Request) {
	var req CreateServiceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.ServiceName == "" {
		writeECSError(w, "InvalidParameterException", "ServiceName is required", http.StatusBadRequest)

		return
	}

	if req.TaskDefinition == "" {
		writeECSError(w, "InvalidParameterException", "TaskDefinition is required", http.StatusBadRequest)

		return
	}

	if err := req.validate(); err != nil {
		handleECSError(w, err)

		return
	}

	s.scheduling.Lock()
	defer s.scheduling.Unlock()

	// The response is the service as it was accepted; its tasks start next.
	svc, err := s.createAndSchedule(r.Context(), &req)

	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, CreateServiceResponse{
		Service: svc,
	})
}

// DeleteService handles the DeleteService action.
func (s *Service) DeleteService(w http.ResponseWriter, r *http.Request) {
	var req DeleteServiceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.Service == "" {
		writeECSError(w, "InvalidParameterException", "Service is required", http.StatusBadRequest)

		return
	}

	s.scheduling.Lock()
	defer s.scheduling.Unlock()

	svc, err := s.storage.DeleteService(r.Context(), req.Cluster, req.Service, req.Force)
	if err == nil {
		err = s.schedule(r.Context(), svc)
	}

	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, DeleteServiceResponse{
		Service: svc,
	})
}

// UpdateService handles the UpdateService action.
func (s *Service) UpdateService(w http.ResponseWriter, r *http.Request) {
	var req UpdateServiceRequest
	if err := service.ReadJSONRequest(r, &req); err != nil {
		writeECSError(w, "SerializationException", "Failed to parse request body", http.StatusBadRequest)

		return
	}

	if req.Service == "" {
		writeECSError(w, "InvalidParameterException", "Service is required", http.StatusBadRequest)

		return
	}

	if req.DesiredCount != nil && !validDesiredCount(*req.DesiredCount) {
		writeECSError(w, errInvalidParameter, msgDesiredCount, http.StatusBadRequest)

		return
	}

	s.scheduling.Lock()
	defer s.scheduling.Unlock()

	svc, err := s.updateAndSchedule(r.Context(), &req)

	if err != nil {
		var ecsErr *Error
		if errors.As(err, &ecsErr) {
			writeECSError(w, ecsErr.Code, ecsErr.Message, http.StatusBadRequest)

			return
		}

		writeECSError(w, "InternalServerError", "Internal server error", http.StatusInternalServerError)

		return
	}

	writeJSONResponse(w, UpdateServiceResponse{
		Service: svc,
	})
}

// writeJSONResponse writes a JSON response with HTTP 200 OK.
func writeJSONResponse(w http.ResponseWriter, v any) {
	service.WriteJSONResponse(w, service.ContentTypeAmzJSON11, v)
}

// writeECSError writes an ECS error response in JSON format.
func writeECSError(w http.ResponseWriter, code, message string, status int) {
	service.WriteJSONError(w, service.ContentTypeAmzJSON11, code, message, status)
}
