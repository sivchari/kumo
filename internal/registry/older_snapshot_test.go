package registry

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service/amplify"
	"github.com/sivchari/kumo/internal/service/apigateway"
	"github.com/sivchari/kumo/internal/service/apigatewayv2"
	"github.com/sivchari/kumo/internal/service/appmesh"
	"github.com/sivchari/kumo/internal/service/appsync"
	"github.com/sivchari/kumo/internal/service/autoscaling"
	"github.com/sivchari/kumo/internal/service/cloudwatchlogs"
	"github.com/sivchari/kumo/internal/service/cognito"
	"github.com/sivchari/kumo/internal/service/ec2"
	"github.com/sivchari/kumo/internal/service/ecr"
	"github.com/sivchari/kumo/internal/service/eks"
	"github.com/sivchari/kumo/internal/service/emrserverless"
	"github.com/sivchari/kumo/internal/service/iam"
	"github.com/sivchari/kumo/internal/service/rekognition"
	"github.com/sivchari/kumo/internal/service/s3"
	"github.com/sivchari/kumo/internal/service/secretsmanager"
	"github.com/sivchari/kumo/internal/service/sns"
	"github.com/sivchari/kumo/internal/service/sqs"
)

// TestSnapshots_WriteIntoEntriesWithoutMaps loads saved entries that lack the
// maps inside them, and makes changes that write into those maps.
func TestSnapshots_WriteIntoEntriesWithoutMaps(t *testing.T) {
	t.Parallel()

	tests := map[string]func(t *testing.T){
		"amplify":        changeAmplify,
		"apigateway":     changeAPIGateway,
		"apigatewayv2":   changeAPIGatewayV2,
		"appmesh":        changeAppMesh,
		"appmesh router": changeAppMeshRouter,
		"appsync":        changeAppSync,
		"autoscaling":    changeAutoScaling,
		"cloudwatchlogs": changeCloudWatchLogs,
		"cognito":        changeCognito,
		"ec2":            changeEC2,
		"ecr":            changeECR,
		"eks":            changeEKS,
		"emrserverless":  changeEMRServerless,
		"iam":            changeIAM,
		"rekognition":    changeRekognition,
		"s3":             changeS3,
		"secretsmanager": changeSecretsManager,
		"sns":            changeSNS,
		"sqs":            changeSQS,
	}

	for name, change := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			change(t)
		})
	}
}

// restore returns state with snapshot loaded into it.
func restore[S json.Unmarshaler](t *testing.T, state S, snapshot string) S {
	t.Helper()

	if err := state.UnmarshalJSON([]byte(snapshot)); err != nil {
		t.Fatalf("load: %v", err)
	}

	return state
}

// must fails the test on an error of a change.
func must(t *testing.T, err error) {
	t.Helper()

	if err != nil {
		t.Fatal(err)
	}
}

func changeAmplify(t *testing.T) {
	t.Helper()

	s := restore(t, amplify.NewMemoryStorage(), `{"apps":{"a":{}}}`)

	_, err := s.CreateBranch(t.Context(), "a", &amplify.CreateBranchInput{BranchName: "main"})
	must(t, err)
}

func changeAPIGateway(t *testing.T) {
	t.Helper()

	// A resource without methods is saved without their map. b has a method, as
	// an API has to for a deployment, and no map of deployments or stages.
	s := restore(t, apigateway.NewMemoryStorage(),
		`{"restApis":{"a":{"api":{},"resources":{"r":{"id":"r","path":"/"}}},"b":{"api":{},`+
			`"resources":{"r":{"id":"r","path":"/","resourceMethods":{"GET":{"methodIntegration":{"type":"MOCK"}}}}}}}}`)

	_, err := s.PutMethod(t.Context(), "a", "r", "GET", &apigateway.PutMethodRequest{})
	must(t, err)

	_, err = s.CreateDeployment(t.Context(), "b", &apigateway.CreateDeploymentRequest{StageName: "dev"})
	must(t, err)

	// Nor is an API without tags saved with a map of them.
	must(t, s.TagResource(t.Context(), "arn:aws:apigateway:us-east-1::/restapis/a", map[string]string{"k": "v"}))
}

func changeAPIGatewayV2(t *testing.T) {
	t.Helper()

	s := restore(t, apigatewayv2.NewMemoryStorage(), `{"apis":{"a":{"api":{}}}}`)

	_, err := s.CreateRoute(t.Context(), "a", &apigatewayv2.CreateRouteRequest{RouteKey: "GET /"})
	must(t, err)

	_, err = s.CreateIntegration(t.Context(), "a", &apigatewayv2.CreateIntegrationRequest{IntegrationType: "MOCK"})
	must(t, err)

	_, err = s.CreateStage(t.Context(), "a", &apigatewayv2.CreateStageRequest{StageName: "dev"})
	must(t, err)

	_, err = s.CreateDeployment(t.Context(), "a", &apigatewayv2.CreateDeploymentRequest{})
	must(t, err)
}

func changeAppMesh(t *testing.T) {
	t.Helper()

	s := restore(t, appmesh.NewMemoryStorage(), `{"meshes":{"m":{}}}`)

	_, err := s.CreateVirtualNode(t.Context(), &appmesh.CreateVirtualNodeInput{MeshName: "m", VirtualNodeName: "n"})
	must(t, err)

	_, err = s.CreateVirtualService(t.Context(), &appmesh.CreateVirtualServiceInput{MeshName: "m", VirtualServiceName: "s"})
	must(t, err)

	_, err = s.CreateVirtualRouter(t.Context(), &appmesh.CreateVirtualRouterInput{MeshName: "m", VirtualRouterName: "r"})
	must(t, err)

	_, err = s.CreateRoute(t.Context(), &appmesh.CreateRouteInput{MeshName: "m", VirtualRouterName: "r", RouteName: "t"})
	must(t, err)
}

func changeAppMeshRouter(t *testing.T) {
	t.Helper()

	s := restore(t, appmesh.NewMemoryStorage(), `{"meshes":{"m":{}},"virtualRouters":{"m":{"r":{}}}}`)

	_, err := s.CreateRoute(t.Context(), &appmesh.CreateRouteInput{MeshName: "m", VirtualRouterName: "r", RouteName: "t"})
	must(t, err)
}

func changeAppSync(t *testing.T) {
	t.Helper()

	s := restore(t, appsync.NewMemoryStorage(), `{"apis":{"a":{}}}`)

	_, err := s.CreateDataSource(t.Context(), &appsync.CreateDataSourceInput{APIID: "a", Name: "d", Type: "NONE"})
	must(t, err)

	_, err = s.CreateResolver(t.Context(), &appsync.CreateResolverInput{
		APIID: "a", TypeName: "Query", FieldName: "f", DataSourceName: "d",
	})
	must(t, err)
}

func changeAutoScaling(t *testing.T) {
	t.Helper()

	s := restore(t, autoscaling.NewMemoryStorage(), `{"GroupRecords":{"g":{}}}`)
	one := 1

	must(t, s.PutLifecycleHook(t.Context(), "g", &autoscaling.LifecycleHookSpecification{
		LifecycleHookName:   "h",
		LifecycleTransition: "autoscaling:EC2_INSTANCE_LAUNCHING",
	}))

	_, err := s.PutScalingPolicy(t.Context(), &autoscaling.ScalingPolicy{
		AutoScalingGroupName: "g", PolicyName: "p", AdjustmentType: "ChangeInCapacity", ScalingAdjustment: &one,
	})
	must(t, err)

	must(t, s.PutScheduledAction(t.Context(), "g", &autoscaling.ScheduledAction{
		ScheduledActionName: "s", Recurrence: "0 0 * * *", DesiredCapacity: &one,
	}))
	must(t, s.SetProcesses(t.Context(), "g", []string{"Launch"}, true))
}

func changeCloudWatchLogs(t *testing.T) {
	t.Helper()

	s := restore(t, cloudwatchlogs.NewMemoryStorage(""), `{"logGroups":{"g":{"group":{}}}}`)
	must(t, s.CreateLogStream(t.Context(), "g", "s"))
}

func changeCognito(t *testing.T) {
	t.Helper()

	s := restore(t, cognito.NewMemoryStorage(), `{"userPools":{"p":{}}}`)

	_, err := s.AdminCreateUser(t.Context(), &cognito.AdminCreateUserRequest{UserPoolID: "p", Username: "u"})
	must(t, err)
}

func changeEC2(t *testing.T) {
	t.Helper()

	id := "lt-0123456789abcdef0"
	s := restore(t, ec2.NewMemoryStorage(), `{"launchTemplates":{"`+id+`":{"ID":"`+id+`","Name":"n"}}}`)

	_, _, err := s.CreateLaunchTemplateVersion(t.Context(), &ec2.NewLaunchTemplateVersion{
		Template: ec2.LaunchTemplateRef{ID: id},
		Data:     url.Values{"InstanceType": {"t3.micro"}},
	})
	must(t, err)
}

func changeECR(t *testing.T) {
	t.Helper()

	s := restore(t, ecr.NewMemoryStorage(), `{"repositories":{"r":{"repository":{}}}}`)

	_, err := s.PutImage(t.Context(), "r", "{}", "latest")
	must(t, err)
}

func changeEKS(t *testing.T) {
	t.Helper()

	s := restore(t, eks.NewMemoryStorage(), `{"clusters":{"c":{}}}`)

	_, err := s.CreateNodegroup(t.Context(), &eks.CreateNodegroupRequest{ClusterName: "c", NodegroupName: "n"})
	must(t, err)
}

func changeEMRServerless(t *testing.T) {
	t.Helper()

	s := restore(t, emrserverless.NewMemoryStorage(), `{"applications":{"a":{"state":"STARTED"}}}`)

	_, err := s.StartJobRun(t.Context(), &emrserverless.StartJobRunInput{
		ApplicationID: "a", ExecutionRoleArn: "r", JobDriver: &emrserverless.JobDriver{},
	})
	must(t, err)
}

func changeIAM(t *testing.T) {
	t.Helper()

	s := restore(t, iam.NewMemoryStorage(), `{"users":{"u":{}}}`)

	_, err := s.CreateAccessKey(t.Context(), "u")
	must(t, err)
}

func changeRekognition(t *testing.T) {
	t.Helper()

	s := restore(t, rekognition.NewMemoryStorage(), `{"collections":{"c":{}}}`)

	_, err := s.IndexFaces(t.Context(), &rekognition.IndexFacesRequest{CollectionID: "c"})
	must(t, err)
}

func changeS3(t *testing.T) {
	t.Helper()

	s := restore(t, s3.NewMemoryStorage(), `{"buckets":{"b":{"versioningStatus":"Enabled"}}}`)

	_, err := s.PutObject(t.Context(), "b", "k", strings.NewReader("body"), nil)
	must(t, err)
}

func changeSecretsManager(t *testing.T) {
	t.Helper()

	s := restore(t, secretsmanager.NewMemoryStorage(), `{"secrets":{"s":{"Name":"s"}}}`)

	_, _, err := s.PutSecretValue(t.Context(), "s", "token", "value", nil, nil)
	must(t, err)
}

func changeSNS(t *testing.T) {
	t.Helper()

	endpoint := "arn:aws:sns:us-east-1:000000000000:endpoint/GCM/app/11111111-2222-3333-4444-555555555555"
	s := restore(t, sns.NewMemoryStorage(""),
		`{"topics":{"t":{"ARN":"t"}},"platformEndpoints":{"`+endpoint+`":{"ARN":"`+endpoint+`"}}}`)

	_, err := s.Subscribe(t.Context(), "t", "sqs", "arn:aws:sqs:us-east-1:000000000000:q", nil)
	must(t, err)

	must(t, s.SetEndpointAttributes(t.Context(), endpoint, map[string]string{"CustomUserData": "d"}))
}

func changeSQS(t *testing.T) {
	t.Helper()

	s := restore(t, sqs.NewMemoryStorage(""), `{"queues":{"q":{"queue":{"URL":"q","Name":"q"},"messages":[{}]}}}`)

	_, err := s.ReceiveMessage(t.Context(), "q", 1, 30, nil)
	must(t, err)
}
