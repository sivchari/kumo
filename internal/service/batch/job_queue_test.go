package batch

import (
	"context"
	"testing"
)

// eksCluster is the member of eksConfiguration that names the cluster.
const eksCluster = "eksClusterArn"

// ofType returns the input of a compute environment with resources of a type.
func ofType(resourceType string) CreateComputeEnvironmentInput {
	return CreateComputeEnvironmentInput{ComputeResources: document{"type": resourceType}}
}

// A queue created without a type takes it from the compute environment it tries first.
func TestMemoryStorage_DerivedTypes(t *testing.T) {
	t.Parallel()

	eks := CreateComputeEnvironmentInput{EksConfiguration: document{eksCluster: fixtureName}}
	tests := []struct {
		name          string
		environment   CreateComputeEnvironmentInput
		orchestration string
		queueType     string
	}{
		{"ec2", ofType(crTypeEC2), orchestrationECS, orchestrationECS},
		{"fargate", ofType(crTypeFargate), orchestrationECS, orchestrationFargate},
		{"spot", ofType(crTypeFargateSpot), orchestrationECS, orchestrationFargate},
		{"instances", ofType(crTypeManagedInstances), orchestrationManagedInstances, orchestrationManagedInstances},
		{"eks", eks, orchestrationEKS, orchestrationEKS},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			ctx := context.Background()
			s := NewMemoryStorage()

			tt.environment.ComputeEnvironmentName = tt.name

			for _, err := range []error{
				second(s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: "later"})),
				second(s.CreateComputeEnvironment(ctx, &tt.environment)),
				second(s.CreateJobQueue(ctx, &CreateJobQueueInput{
					JobQueueName:            tt.name,
					ComputeEnvironmentOrder: []ComputeEnvironmentOrder{{"later", 2}, {tt.name, 1}},
				})),
			} {
				if err != nil {
					t.Fatal(err)
				}
			}

			environments, err := s.DescribeComputeEnvironments(ctx, []string{tt.name})
			if err != nil {
				t.Fatal(err)
			}

			queues, err := s.DescribeJobQueues(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}

			if got := environments[0].ContainerOrchestrationType; got != tt.orchestration {
				t.Errorf("containerOrchestrationType = %q, want %q", got, tt.orchestration)
			}

			if got := queues[0].JobQueueType; got != tt.queueType {
				t.Errorf("jobQueueType = %q, want %q", got, tt.queueType)
			}
		})
	}
}
