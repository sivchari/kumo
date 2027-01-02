package ecs

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

const (
	controllerECS = "ECS"

	rolloutInProgress = "IN_PROGRESS"
	rolloutCompleted  = "COMPLETED"

	deploymentSuccessful = "SUCCESSFUL"

	// maxEvents is how many events ECS reports for a service.
	maxEvents = 100
	// maxDeployments bounds the history that is kept of each service.
	maxDeployments = 100
)

// ServiceEvent is something that happened to a service.
type ServiceEvent struct {
	ID        string     `json:"id"`
	CreatedAt *Timestamp `json:"createdAt"`
	Message   string     `json:"message"`
}

// ServiceDeployment is one deployment in the history of a service. kumo runs the
// tasks of a deployment at once, so each one it records has succeeded.
type ServiceDeployment struct {
	ServiceDeploymentArn    string            `json:"serviceDeploymentArn"`
	ServiceArn              string            `json:"serviceArn"`
	ClusterArn              string            `json:"clusterArn"`
	Status                  string            `json:"status"`
	CreatedAt               *Timestamp        `json:"createdAt"`
	StartedAt               *Timestamp        `json:"startedAt"`
	FinishedAt              *Timestamp        `json:"finishedAt"`
	UpdatedAt               *Timestamp        `json:"updatedAt"`
	DeploymentConfiguration map[string]any    `json:"deploymentConfiguration,omitempty"`
	SourceServiceRevisions  []ServiceRevision `json:"sourceServiceRevisions,omitempty"`
	TargetServiceRevision   ServiceRevision   `json:"targetServiceRevision"`
}

// ServiceRevision is what a deployment runs.
type ServiceRevision struct {
	Arn                string `json:"arn"`
	RequestedTaskCount int    `json:"requestedTaskCount"`
	RunningTaskCount   int    `json:"runningTaskCount"`
	PendingTaskCount   int    `json:"pendingTaskCount"`
}

// deployedByECS reports whether ECS itself deploys the service, which is what
// has rollout states and a deployment history.
func (s *ServiceResource) deployedByECS() bool {
	return s.DeploymentController == nil || s.DeploymentController.Type == controllerECS
}

// beginRollout marks a new deployment of the service as in progress.
func (s *ServiceResource) beginRollout(deployment *Deployment) {
	if s.deployedByECS() {
		deployment.RolloutState = rolloutInProgress
		deployment.RolloutStateReason = "ECS deployment " + deployment.ID + " in progress."
	}
}

// addEventf records an event of the service, the newest first.
func (s *ServiceResource) addEventf(format string, args ...any) {
	event := ServiceEvent{
		ID:        generateID(),
		CreatedAt: newTimestamp(),
		Message:   "(service " + s.ServiceName + ") " + fmt.Sprintf(format, args...),
	}
	// A new array, as a response may hold the old one still.
	s.Events = append([]ServiceEvent{event}, s.Events[:min(len(s.Events), maxEvents-1)]...)
}

// taskList returns the tasks as events name them.
func taskList(arns []string) string {
	names := make([]string, len(arns))
	for i, arn := range arns {
		names[i] = "(task " + extractClusterName(arn) + ")"
	}

	return strings.Join(names, " ")
}

// settleLocked records what reconciling the service changed, and ends its
// rollout once it runs what it wants. The caller must hold the lock.
func (m *MemoryStorage) settleLocked(svc *ServiceResource, started, stopped []string) {
	if len(stopped) > 0 {
		svc.addEventf("has stopped %d running tasks: %s.", len(stopped), taskList(stopped))
	}

	if len(started) > 0 {
		svc.addEventf("has started %d tasks: %s.", len(started), taskList(started))
	}

	if svc.Status != statusActive || svc.RunningCount != svc.DesiredCount {
		return
	}

	rolledOut := len(svc.Deployments) > 0 && svc.Deployments[0].RolloutState == rolloutInProgress
	if rolledOut {
		m.completeRolloutLocked(svc)
	}

	if rolledOut || len(started)+len(stopped) > 0 {
		svc.addEventf("has reached a steady state.")
	}
}

// completeRolloutLocked ends the rollout of the primary deployment and adds it
// to the history of the service. The caller must hold the lock.
func (m *MemoryStorage) completeRolloutLocked(svc *ServiceResource) {
	primary := &svc.Deployments[0]
	primary.RolloutState = rolloutCompleted
	primary.RolloutStateReason = "ECS deployment " + primary.ID + " completed."
	svc.addEventf("(deployment %s) deployment completed.", primary.ID)

	name := extractClusterName(svc.ClusterArn) + "/" + svc.ServiceName
	arn := func(kind, id string) string {
		return fmt.Sprintf("arn:aws:ecs:%s:%s:%s/%s/%s", m.region, service.AccountID(), kind, name, id)
	}
	now := newTimestamp()
	deployment := ServiceDeployment{
		ServiceDeploymentArn:    arn("service-deployment", generateID()),
		ServiceArn:              svc.ServiceArn,
		ClusterArn:              svc.ClusterArn,
		Status:                  deploymentSuccessful,
		CreatedAt:               primary.CreatedAt,
		StartedAt:               primary.CreatedAt,
		FinishedAt:              now,
		UpdatedAt:               now,
		DeploymentConfiguration: svc.DeploymentConfiguration,
		TargetServiceRevision: ServiceRevision{
			Arn:                arn("service-revision", strings.TrimPrefix(primary.ID, deploymentPrefix)),
			RequestedTaskCount: svc.DesiredCount,
			RunningTaskCount:   svc.RunningCount,
		},
	}

	history := m.ServiceHistory[svc.ServiceArn]
	if n := len(history); n > 0 {
		deployment.SourceServiceRevisions = []ServiceRevision{history[n-1].TargetServiceRevision}
	}

	history = append(history, deployment)
	m.ServiceHistory[svc.ServiceArn] = history[max(len(history)-maxDeployments, 0):]
}

// ListServiceDeployments returns the history of a service, newest first.
func (m *MemoryStorage) ListServiceDeployments(_ context.Context, cluster, ref string) ([]ServiceDeployment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	svc, ok := m.findServiceLocked(m.resolveClusterArn(cluster), ref)
	if !ok {
		return nil, &Error{Code: errServiceNotFound, Message: msgServiceNotFound}
	}

	history := slices.Clone(m.ServiceHistory[svc.ServiceArn])
	slices.Reverse(history)

	return history, nil
}

// DescribeServiceDeployments returns the deployments of the ARNs, and a failure
// for each ARN that has none.
func (m *MemoryStorage) DescribeServiceDeployments(_ context.Context, arns []string) ([]ServiceDeployment, []Failure) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	deployments := []ServiceDeployment{}
	failures := []Failure{}

	for _, arn := range arns {
		found := false

		for _, history := range m.ServiceHistory {
			i := slices.IndexFunc(history, func(d ServiceDeployment) bool { return d.ServiceDeploymentArn == arn })
			if i >= 0 {
				deployments, found = append(deployments, history[i]), true

				break
			}
		}

		if !found {
			failures = append(failures, Failure{Arn: arn, Reason: failureMissing})
		}
	}

	return deployments, failures
}
