package ecs

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sivchari/kumo/internal/service"
)

// Members of container definitions that kumo reads.
const (
	memberName         = "name"
	memberImage        = "image"
	memberPortMappings = "portMappings"
	memberContainer    = "containerPort"
	memberHost         = "hostPort"
)

// unitsPerCPU and mebibytesPerGB are what a vCPU and a GB of a task size are.
const (
	unitsPerCPU    = 1024
	mebibytesPerGB = 1024
)

// ContainerDefinition is a container of a task definition: its members as they
// were given, with the defaults that ECS fills in.
type ContainerDefinition map[string]any

// Name returns the name of the container.
func (c ContainerDefinition) Name() string {
	name, _ := c[memberName].(string)

	return name
}

// Image returns the image of the container.
func (c ContainerDefinition) Image() string {
	image, _ := c[memberImage].(string)

	return image
}

// portMappings returns the port mappings of the container.
func (c ContainerDefinition) portMappings() []map[string]any {
	list, _ := c[memberPortMappings].([]any)
	mappings := make([]map[string]any, 0, len(list))

	for _, item := range list {
		if mapping, ok := item.(map[string]any); ok {
			mappings = append(mappings, mapping)
		}
	}

	return mappings
}

// listens reports whether the container has a mapping of the port.
func (c ContainerDefinition) listens(port int) bool {
	return slices.ContainsFunc(c.portMappings(), func(m map[string]any) bool {
		number, ok := m[memberContainer].(float64)

		return ok && int(number) == port
	})
}

// applyDefaults fills what ECS reports for every container of the network mode.
func (c ContainerDefinition) applyDefaults(networkMode string) {
	setDefault(c, "cpu", 0)
	setDefault(c, "essential", true)

	for _, name := range []string{"environment", "mountPoints", "volumesFrom", "systemControls", memberPortMappings} {
		setDefault(c, name, []any{})
	}

	for _, mapping := range c.portMappings() {
		setDefault(mapping, "protocol", "tcp")

		port, ok := mapping[memberContainer]
		if !ok {
			continue
		}

		switch networkMode {
		case networkModeAwsvpc:
			setDefault(mapping, memberHost, port)
		case networkModeBridge, "":
			setDefault(mapping, memberHost, 0)
		}
	}

	if check, ok := c["healthCheck"].(map[string]any); ok {
		setDefault(check, "interval", 30)
		setDefault(check, "timeout", 5)
		setDefault(check, "retries", 3)
	}
}

// setDefault gives the member the value unless it has one.
func setDefault(object map[string]any, name string, value any) {
	if object[name] == nil {
		object[name] = value
	}
}

// MarshalJSON encodes the task definition with the members it keeps.
func (t *TaskDefinition) MarshalJSON() ([]byte, error) {
	type fields TaskDefinition

	return joinMembers((*fields)(t), t.Members)
}

// UnmarshalJSON decodes the task definition, keeping the members it has no field
// for.
func (t *TaskDefinition) UnmarshalJSON(data []byte) error {
	type fields TaskDefinition

	members, err := splitMembers(data, (*fields)(t))
	if err != nil {
		return err
	}

	t.Members = members

	return nil
}

// complete normalizes the sizes of the task and fills what ECS reports for every
// task definition.
func (t *TaskDefinition) complete() error {
	var err error

	if t.CPU, err = taskSize(t.CPU, "vcpu", unitsPerCPU); err != nil {
		return err
	}

	if t.Memory, err = taskSize(t.Memory, "gb", mebibytesPerGB); err != nil {
		return err
	}

	for _, container := range t.ContainerDefinitions {
		container.applyDefaults(t.NetworkMode)
	}

	if t.Members == nil {
		t.Members = Members{}
	}

	t.Members["volumes"], err = completeVolumes(t.Members["volumes"])
	if err != nil {
		return err
	}

	for name, value := range map[string]string{"placementConstraints": "[]", "enableFaultInjection": "false"} {
		if t.Members[name] == nil {
			t.Members[name] = json.RawMessage(value)
		}
	}

	return nil
}

// taskSize returns the size of a task as an integer, converting one given in the
// unit, and "" when there is none.
func taskSize(size, unit string, factor float64) (string, error) {
	if size == "" {
		return "", nil
	}

	number, inUnit := strings.CutSuffix(strings.ToLower(strings.TrimSpace(size)), unit)
	if !inUnit {
		factor = 1
	}

	value, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
	if err != nil || value <= 0 {
		return "", &Error{Code: errClient, Message: fmt.Sprintf("Invalid task size: %s", size)}
	}

	return strconv.Itoa(int(value * factor)), nil
}

// completeVolumes fills what ECS reports for each volume.
func completeVolumes(raw json.RawMessage) (json.RawMessage, error) {
	volumes := []map[string]any{}
	if raw != nil {
		if err := json.Unmarshal(raw, &volumes); err != nil {
			return nil, &Error{Code: errClient, Message: "volumes must be a list of volumes"}
		}
	}

	for _, volume := range volumes {
		if docker, ok := volume["dockerVolumeConfiguration"].(map[string]any); ok {
			setDefault(docker, "scope", "task")
			setDefault(docker, "driver", "local")
		}

		// A volume that names no source is one of the host.
		if !slices.ContainsFunc([]string{
			"host", "dockerVolumeConfiguration", "efsVolumeConfiguration",
			"fsxWindowsFileServerVolumeConfiguration", "s3filesVolumeConfiguration", "configuredAtLaunch",
		}, func(source string) bool { return volume[source] != nil }) {
			volume["host"] = map[string]any{}
		}
	}

	data, err := json.Marshal(volumes)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal volumes: %w", err)
	}

	return data, nil
}

// reported returns the task definition as ECS reports it, which is without its
// tags.
func (t *TaskDefinition) reported() *TaskDefinition {
	out := *t
	out.Tags = nil

	return &out
}

// RegisterTaskDefinition registers a new task definition.
func (m *MemoryStorage) RegisterTaskDefinition(_ context.Context, req *RegisterTaskDefinitionRequest) (*TaskDefinition, error) {
	td := req.TaskDefinition
	if err := td.complete(); err != nil {
		return nil, err
	}

	if slices.Contains(td.RequiresCompatibilities, launchTypeFargate) {
		if err := checkFargate(&td); err != nil {
			return nil, err
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	td.Revision = len(m.TaskDefFamilies[td.Family]) + 1
	td.TaskDefinitionArn = m.taskDefinitionArn(td.Family, td.Revision)
	td.Status = statusActive
	td.Compatibilities = compatibilities(&td)
	td.RegisteredAt = newTimestamp()
	td.RegisteredBy = fmt.Sprintf("arn:aws:iam::%s:root", service.AccountID())
	td.DeregisteredAt, td.DeleteRequestedAt = nil, nil

	m.TaskDefinitions[td.TaskDefinitionArn] = &td
	m.TaskDefFamilies[td.Family] = append(m.TaskDefFamilies[td.Family], td.TaskDefinitionArn)

	m.saveLocked()

	out := td

	return &out, nil
}

// compatibilities returns what the task definition can be launched on.
func compatibilities(td *TaskDefinition) []string {
	all := append([]string{launchTypeEC2}, td.RequiresCompatibilities...)
	if checkFargate(td) == nil {
		all = append(all, launchTypeFargate)
	}

	slices.Sort(all)

	return slices.Compact(all)
}

// DeregisterTaskDefinition deregisters a task definition.
func (m *MemoryStorage) DeregisterTaskDefinition(_ context.Context, taskDefinition string) (*TaskDefinition, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	td, ok := m.TaskDefinitions[m.resolveTaskDefinitionArn(taskDefinition)]
	if !ok {
		return nil, &Error{Code: errClient, Message: "The specified task definition was not found"}
	}

	if td.Status == statusDeleteInProgress {
		return nil, &Error{Code: errClient, Message: "The specified task definition is being deleted"}
	}

	td.Status = statusInactive
	td.DeregisteredAt = cmp.Or(td.DeregisteredAt, newTimestamp())

	m.saveLocked()

	out := *td

	return &out, nil
}
