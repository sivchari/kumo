//go:build integration

package integration

import (
	"fmt"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ecs"
	"github.com/aws/aws-sdk-go-v2/service/ecs/types"
	"github.com/sivchari/golden"
)

// uniqueECSName returns a name that no earlier run used, for what is kept after
// a test: the revisions of a family and the names of deleted services.
func uniqueECSName(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, time.Now().UnixNano())
}

// unstamped clears what differs from run to run in a task definition.
func unstamped(td *types.TaskDefinition) *types.TaskDefinition {
	td.Family, td.TaskDefinitionArn, td.RegisteredAt, td.DeregisteredAt, td.Revision = nil, nil, nil, nil, 0

	return td
}

// A task definition that says it runs on Fargate has to be able to.
func TestECS_TaskDefinitionFargate(t *testing.T) {
	client := newECSClient(t)
	family := uniqueECSName("fargate")
	got := map[string]any{}

	for name, size := range map[string]struct {
		cpu, memory string
		network     types.NetworkMode
	}{
		"smallest":            {cpu: "256", memory: "512", network: types.NetworkModeAwsvpc},
		"in vCPU and GB":      {cpu: ".5 vCPU", memory: "4 GB", network: types.NetworkModeAwsvpc},
		"largest of 4 vCPU":   {cpu: "4096", memory: "30720", network: types.NetworkModeAwsvpc},
		"largest of 8 vCPU":   {cpu: "8192", memory: "61440", network: types.NetworkModeAwsvpc},
		"bridge":              {cpu: "256", memory: "512", network: types.NetworkModeBridge},
		"no size":             {network: types.NetworkModeAwsvpc},
		"too much memory":     {cpu: "256", memory: "4096", network: types.NetworkModeAwsvpc},
		"memory off the step": {cpu: "8192", memory: "17408", network: types.NetworkModeAwsvpc},
		"unknown cpu":         {cpu: "300", memory: "512", network: types.NetworkModeAwsvpc},
		"not a size":          {cpu: "lots", memory: "512", network: types.NetworkModeAwsvpc},
	} {
		in := &ecs.RegisterTaskDefinitionInput{
			Family: aws.String(family), NetworkMode: size.network,
			RequiresCompatibilities: []types.Compatibility{types.CompatibilityFargate},
			ContainerDefinitions:    []types.ContainerDefinition{{Name: aws.String("app"), Image: aws.String("nginx")}},
		}
		if size.cpu != "" {
			in.Cpu, in.Memory = aws.String(size.cpu), aws.String(size.memory)
		}

		out, err := client.RegisterTaskDefinition(t.Context(), in)
		if err != nil {
			got[name] = ecsCodeOf(t, err)

			continue
		}

		td := out.TaskDefinition
		got[name] = fmt.Sprintf("%s CPU %s MiB %v", aws.ToString(td.Cpu), aws.ToString(td.Memory), td.Compatibilities)
	}

	golden.New(t).Assert(t.Name(), got)
}

// A task definition is described with every member it was registered with, and
// with the defaults of ECS, which Terraform expects to find.
func TestECS_TaskDefinitionMembers(t *testing.T) {
	client := newECSClient(t)
	ctx := t.Context()
	registered, err := client.RegisterTaskDefinition(ctx, &ecs.RegisterTaskDefinitionInput{
		Family:      aws.String(uniqueECSName("members")),
		Cpu:         aws.String("1 vCPU"),
		Memory:      aws.String("2GB"),
		NetworkMode: types.NetworkModeAwsvpc,
		IpcMode:     types.IpcModeTask,
		PidMode:     types.PidModeTask,
		TaskRoleArn: aws.String("arn:aws:iam::000000000000:role/task"),
		RuntimePlatform: &types.RuntimePlatform{
			CpuArchitecture: types.CPUArchitectureArm64, OperatingSystemFamily: types.OSFamilyLinux,
		},
		EphemeralStorage: &types.EphemeralStorage{SizeInGiB: 40},
		PlacementConstraints: []types.TaskDefinitionPlacementConstraint{{
			Type: types.TaskDefinitionPlacementConstraintTypeMemberOf, Expression: aws.String("attribute:ecs.os-type == linux"),
		}},
		ProxyConfiguration: &types.ProxyConfiguration{
			ContainerName: aws.String("app"), Type: types.ProxyConfigurationTypeAppmesh,
			Properties: []types.KeyValuePair{{Name: aws.String("AppPorts"), Value: aws.String("80")}},
		},
		Volumes: []types.Volume{
			{Name: aws.String("scratch")},
			{Name: aws.String("host"), Host: &types.HostVolumeProperties{SourcePath: aws.String("/var/data")}},
			{Name: aws.String("docker"), DockerVolumeConfiguration: &types.DockerVolumeConfiguration{}},
			{Name: aws.String("shared"), EfsVolumeConfiguration: &types.EFSVolumeConfiguration{
				FileSystemId: aws.String("fs-12345678"), TransitEncryption: types.EFSTransitEncryptionEnabled,
			}},
		},
		ContainerDefinitions: []types.ContainerDefinition{{
			Name:              aws.String("app"),
			Image:             aws.String("nginx:latest"),
			Cpu:               512,
			Memory:            aws.Int32(1024),
			MemoryReservation: aws.Int32(512),
			PortMappings:      []types.PortMapping{{ContainerPort: aws.Int32(80), Name: aws.String("web")}},
			Environment:       []types.KeyValuePair{{Name: aws.String("STAGE"), Value: aws.String("test")}},
			EnvironmentFiles:  []types.EnvironmentFile{{Type: types.EnvironmentFileTypeS3, Value: aws.String("arn:aws:s3:::env/app.env")}},
			Secrets:           []types.Secret{{Name: aws.String("TOKEN"), ValueFrom: aws.String("arn:aws:ssm:us-east-1:000000000000:parameter/token")}},
			LogConfiguration: &types.LogConfiguration{
				LogDriver: types.LogDriverAwslogs, Options: map[string]string{"awslogs-group": "app"},
			},
			HealthCheck:  &types.HealthCheck{Command: []string{"CMD", "true"}},
			MountPoints:  []types.MountPoint{{SourceVolume: aws.String("scratch"), ContainerPath: aws.String("/scratch")}},
			DependsOn:    []types.ContainerDependency{{ContainerName: aws.String("init"), Condition: types.ContainerConditionSuccess}},
			Ulimits:      []types.Ulimit{{Name: types.UlimitNameNofile, SoftLimit: 1024, HardLimit: 2048}},
			DockerLabels: map[string]string{"team": "a"},
			LinuxParameters: &types.LinuxParameters{
				InitProcessEnabled: aws.Bool(true), Capabilities: &types.KernelCapabilities{Drop: []string{"ALL"}},
			},
			RepositoryCredentials: &types.RepositoryCredentials{CredentialsParameter: aws.String("arn:aws:secretsmanager:us-east-1:000000000000:secret:registry")},
			User:                  aws.String("1000"),
			WorkingDirectory:      aws.String("/srv"),
			StopTimeout:           aws.Int32(20),
		}, {
			Name: aws.String("init"), Image: aws.String("busybox"), Essential: aws.Bool(false),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}

	described, err := client.DescribeTaskDefinition(ctx, &ecs.DescribeTaskDefinitionInput{
		TaskDefinition: registered.TaskDefinition.TaskDefinitionArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	if described.TaskDefinition.RegisteredAt == nil {
		t.Error("the task definition does not say when it was registered")
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), unstamped(described.TaskDefinition))
}
