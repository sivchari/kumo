package eks

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// call runs a handler with a body and the path values of its route.
func call(t *testing.T, handler http.HandlerFunc, body string, path ...string) (status int, response map[string]map[string]any) {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
	for i, name := range []string{"name", "nodegroupName"}[:len(path)] {
		req.SetPathValue(name, path[i])
	}

	recorder := httptest.NewRecorder()
	handler(recorder, req)

	// An error has strings where a resource has an object.
	_ = json.Unmarshal(recorder.Body.Bytes(), &response)

	return recorder.Code, response
}

const (
	testRole    = `"arn:aws:iam::123456789012:role/r"`
	testCluster = `{"name":"c","roleArn":` + testRole + `,"resourcesVpcConfig":{"subnetIds":["subnet-a","subnet-b"]}}`
	testNodes   = `{"nodegroupName":"n","nodeRole":` + testRole + `,"subnets":["subnet-a"]}`
)

// fakeNetwork is an EC2 that has the subnets of vpcs.
type fakeNetwork struct {
	vpcs map[string]string // VPC of each subnet
}

func (n fakeNetwork) Subnets(_ context.Context, ids []string) ([]Subnet, error) {
	subnets := make([]Subnet, len(ids))

	for i, id := range ids {
		vpc, ok := n.vpcs[id]
		if !ok {
			return nil, InvalidParameter("unknown subnet " + id)
		}

		subnets[i] = Subnet{ID: id, VpcID: vpc, AvailabilityZone: id}
	}

	return subnets, nil
}

func (fakeNetwork) SecurityGroupVPC(context.Context, string) (string, error) { return "vpc", nil }

func (fakeNetwork) CreateClusterSecurityGroup(context.Context, string, string) (string, error) {
	return "sg-new", nil
}

func (fakeNetwork) DeleteSecurityGroup(context.Context, string) error { return nil }

// fakeCompute records the Auto Scaling groups it was asked for.
type fakeCompute struct {
	fail   error
	groups []string
}

func (*fakeCompute) LaunchTemplate(context.Context, *LaunchTemplate) (*Template, error) {
	return nil, InvalidParameter("no launch template")
}

func (c *fakeCompute) CreateNodes(_ context.Context, nodes *Nodes) error {
	if c.fail != nil {
		return c.fail
	}

	c.groups = append(c.groups, nodes.Group)

	return nil
}

func (*fakeCompute) DeleteNodes(context.Context, string) error { return nil }

func TestService_CreateNodegroup_NodesCannotBeCreated(t *testing.T) {
	t.Parallel()

	compute := &fakeCompute{fail: InvalidParameter("no capacity")}
	s := New(NewMemoryStorage())
	s.SetCompute(compute)
	call(t, s.CreateCluster, testCluster)

	if status, _ := call(t, s.CreateNodegroup, testNodes, "c"); status != http.StatusBadRequest {
		t.Errorf("status = %d, want the refusal of Auto Scaling", status)
	}

	if status, _ := call(t, s.DescribeNodegroup, "", "c", "n"); status != http.StatusNotFound {
		t.Errorf("node group without nodes is described with status %d", status)
	}

	compute.fail = nil
	if status, _ := call(t, s.CreateNodegroup, testNodes, "c"); status != http.StatusOK || len(compute.groups) != 1 {
		t.Errorf("creating it again: status %d, groups %v", status, compute.groups)
	}
}

// Members newer than the SDK the integration tests use are kept as the others.
func TestService_KeepsNewerMembers(t *testing.T) {
	t.Parallel()

	s := New(NewMemoryStorage())
	cluster := map[string]any{
		"kubeApiServerConfig":         map[string]any{"eventTtl": "2h"},
		"kubeControllerManagerConfig": map[string]any{"podGcControllerConfig": map[string]any{"terminatedPodGcThreshold": 5.0}},
		"kubeSchedulerConfig":         map[string]any{"nodeResourcesFit": map[string]any{}},
		"kubernetesNetworkConfig": map[string]any{
			"elasticLoadBalancing": map[string]any{"gatewayApi": map[string]any{"crds": map[string]any{"managed": true}}},
		},
		"resourcesVpcConfig": map[string]any{"subnetIds": []any{"subnet-a", "subnet-b"}, "controlPlaneEgressMode": "CUSTOMER_ROUTED"},
		"outpostConfig": map[string]any{
			"outpostArns":              []any{"arn:aws:outposts:us-east-1:123456789012:outpost/op-1"},
			"controlPlaneInstanceType": "m5.large",
			"controlPlanePlacement":    map[string]any{"spreadLevel": "host"},
			"etcdInstanceType":         "r5.large",
			"etcdPlacement":            map[string]any{"spreadLevel": "rack"},
		},
	}
	nodegroup := map[string]any{
		"warmPoolConfig": map[string]any{"enabled": true, "minSize": 1.0, "poolState": "STOPPED"},
		"updateConfig":   map[string]any{"maxUnavailable": 1.0, "updateStrategy": "MINIMAL"},
	}

	callWith(t, s.CreateCluster, testCluster, cluster)
	callWith(t, s.CreateNodegroup, testNodes, nodegroup, "c")

	_, described := call(t, s.DescribeCluster, "", "c")
	if !holds(described["cluster"], cluster) {
		t.Errorf("cluster = %v", described["cluster"])
	}

	_, describedNodegroup := call(t, s.DescribeNodegroup, "", "c", "n")
	if !holds(describedNodegroup["nodegroup"], nodegroup) {
		t.Errorf("node group = %v", describedNodegroup["nodegroup"])
	}
}

// callWith runs a handler with base and the members that replace its own, and
// expects it to accept them.
func callWith(t *testing.T, handler http.HandlerFunc, base string, members map[string]any, path ...string) {
	t.Helper()

	body := map[string]any{}
	if err := json.Unmarshal([]byte(base), &body); err != nil {
		t.Fatal(err)
	}

	maps.Copy(body, members)

	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	if status, response := call(t, handler, string(data), path...); status != http.StatusOK {
		t.Fatalf("status = %d: %v", status, response)
	}
}

// holds reports whether every member of want is in got.
func holds(got, want any) bool {
	members, ok := want.(map[string]any)
	if !ok {
		return reflect.DeepEqual(got, want)
	}

	object, ok := got.(map[string]any)
	for key, value := range members {
		ok = ok && holds(object[key], value)
	}

	return ok
}

// A cluster of an earlier version names subnets EC2 never had, and its
// placement as a string.
func TestService_ClusterOfEarlierSnapshot(t *testing.T) {
	t.Parallel()

	storage := NewMemoryStorage()
	if err := storage.UnmarshalJSON([]byte(`{"clusters":{"c":{"name":"c","version":"1.29","status":"ACTIVE",
		"outpostConfig":{"controlPlanePlacement":"group"},
		"resourcesVpcConfig":{"subnetIds":["subnet-11111111"],"vpcId":"vpc-b967b9f3-599f-455",
		"clusterSecurityGroupId":"sg-cb17d8cb-b750-467"}}},"nodegroups":{"c":{}},"requests":null}`)); err != nil {
		t.Fatal(err)
	}

	s := New(storage)
	s.SetNetwork(fakeNetwork{vpcs: map[string]string{"subnet-a": "vpc"}})

	if status, response := call(t, s.CreateNodegroup, testNodes, "c"); status != http.StatusOK {
		t.Errorf("CreateNodegroup: status = %d: %v", status, response)
	}

	_, described := call(t, s.DescribeCluster, "", "c")
	if got := described["cluster"]["outpostConfig"]; !reflect.DeepEqual(got, map[string]any{"controlPlanePlacement": map[string]any{"groupName": "group"}}) {
		t.Errorf("outpostConfig = %v", got)
	}
}

// accepted reports whether a check passed, which otherwise it refuses as an
// invalid parameter.
func accepted(t *testing.T, err error) bool {
	t.Helper()

	var apiErr *Error
	if err != nil && (!errors.As(err, &apiErr) || apiErr.Code != errInvalidParameter) {
		t.Errorf("unexpected error %v", err)
	}

	return err == nil
}

// The limits of each member are tried on both sides, as off by one is the
// mistake to make with them.
func TestCheckCreateCluster_Limits(t *testing.T) {
	t.Parallel()

	for name, tc := range map[string]struct {
		cluster string // members of CreateCluster that replace those of testCluster
		ok      bool
	}{
		"name of 100":              {`{"name":"` + strings.Repeat("a", 100) + `"}`, true},
		"name of 101":              {`{"name":"` + strings.Repeat("a", 101) + `"}`, false},
		"name starting with -":     {`{"name":"-a"}`, false},
		"newest version":           {`{"version":"1.37"}`, true},
		"oldest version":           {`{"version":"1.32"}`, true},
		"version before":           {`{"version":"1.31"}`, false},
		"service CIDR /12":         {`{"kubernetesNetworkConfig":{"serviceIpv4Cidr":"10.16.0.0/12"}}`, true},
		"service CIDR /11":         {`{"kubernetesNetworkConfig":{"serviceIpv4Cidr":"10.0.0.0/11"}}`, false},
		"service CIDR /24":         {`{"kubernetesNetworkConfig":{"serviceIpv4Cidr":"192.168.1.0/24"}}`, true},
		"service CIDR /25":         {`{"kubernetesNetworkConfig":{"serviceIpv4Cidr":"192.168.1.0/25"}}`, false},
		"service CIDR past 172/12": {`{"kubernetesNetworkConfig":{"serviceIpv4Cidr":"172.32.0.0/16"}}`, false},
		"service CIDR with IPv6":   {`{"kubernetesNetworkConfig":{"ipFamily":"ipv6","serviceIpv4Cidr":"10.0.0.0/16"}}`, false},
		"remote network /8":        {`{"remoteNetworkConfig":{"remoteNodeNetworks":[{"cidrs":["10.0.0.0/8"]}]}}`, true},
		"remote network public":    {`{"remoteNetworkConfig":{"remotePodNetworks":[{"cidrs":["8.8.8.0/24"]}]}}`, false},
		"two remote networks":      {`{"remoteNetworkConfig":{"remoteNodeNetworks":[{},{}]}}`, false},
		"IPv6 public CIDR on IPv4": {`{"resourcesVpcConfig":{"subnetIds":["a","b"],"publicAccessCidrs":["::/0"]}}`, false},
		"five security groups":     {`{"resourcesVpcConfig":{"subnetIds":["a","b"],"securityGroupIds":["1","2","3","4","5"]}}`, true},
		"six security groups":      {`{"resourcesVpcConfig":{"subnetIds":["a","b"],"securityGroupIds":["1","2","3","4","5","6"]}}`, false},
		"two encryption configs":   {`{"encryptionConfig":[{},{}]}`, false},
		"other encrypted resource": {`{"encryptionConfig":[{"resources":["configmaps"]}]}`, false},
		"outpost without type":     {`{"outpostConfig":{"outpostArns":["arn:aws:outposts:us-east-1:123456789012:outpost/op-1"]}}`, false},
		"tag value of 256":         {`{"tags":{"k":"` + strings.Repeat("v", 256) + `"}}`, true},
		"tag value of 257":         {`{"tags":{"k":"` + strings.Repeat("v", 257) + `"}}`, false},
		"tag key of 129":           {`{"tags":{"` + strings.Repeat("k", 129) + `":""}}`, false},
	} {
		var req CreateClusterRequest
		if err := errors.Join(json.Unmarshal([]byte(testCluster), &req), json.Unmarshal([]byte(tc.cluster), &req)); err != nil {
			t.Fatal(name, err)
		}

		if got := accepted(t, checkCreateCluster(&req)); got != tc.ok {
			t.Errorf("cluster with %s: accepted = %t", name, got)
		}
	}
}

func TestCheckCreateNodegroup_Limits(t *testing.T) {
	t.Parallel()

	override := `{"minRepairWaitTimeMins":1,"nodeMonitoringCondition":"c","nodeUnhealthyReason":"r","repairAction":"Reboot"}`

	for name, tc := range map[string]struct {
		nodegroup string // members of CreateNodegroup added to testNodes
		ok        bool
	}{
		"name of 63":                {`{"nodegroupName":"` + strings.Repeat("a", 63) + `"}`, true},
		"name of 64":                {`{"nodegroupName":"` + strings.Repeat("a", 64) + `"}`, false},
		"no nodes":                  {`{"scalingConfig":{"minSize":0,"desiredSize":0,"maxSize":1}}`, true},
		"maxSize 0":                 {`{"scalingConfig":{"minSize":0,"desiredSize":0,"maxSize":0}}`, false},
		"empty scaling config":      {`{"scalingConfig":{}}`, true},
		"unknown AMI type":          {`{"amiType":"AL9"}`, false},
		"label of 63":               {`{"labels":{"k":"` + strings.Repeat("v", 63) + `"}}`, true},
		"label of 64":               {`{"labels":{"k":"` + strings.Repeat("v", 64) + `"}}`, false},
		"taint without a value":     {`{"taints":[{"key":"k","effect":"NO_EXECUTE"}]}`, true},
		"taint without a key":       {`{"taints":[{"effect":"NO_EXECUTE"}]}`, false},
		"unknown taint effect":      {`{"taints":[{"key":"k","effect":"NoSchedule"}]}`, false},
		"100 unavailable":           {`{"updateConfig":{"maxUnavailable":100}}`, true},
		"101 unavailable":           {`{"updateConfig":{"maxUnavailable":101}}`, false},
		"0 percent unavailable":     {`{"updateConfig":{"maxUnavailablePercentage":0}}`, false},
		"both unavailable":          {`{"updateConfig":{"maxUnavailable":1,"maxUnavailablePercentage":1}}`, false},
		"repair both ways":          {`{"nodeRepairConfig":{"maxUnhealthyNodeThresholdCount":1,"maxUnhealthyNodeThresholdPercentage":1}}`, false},
		"repair 101 percent":        {`{"nodeRepairConfig":{"maxParallelNodesRepairedPercentage":101}}`, false},
		"repair override":           {`{"nodeRepairConfig":{"nodeRepairConfigOverrides":[` + override + `]}}`, true},
		"part of a repair override": {`{"nodeRepairConfig":{"nodeRepairConfigOverrides":[{"repairAction":"Reboot"}]}}`, false},
		"unknown warm pool state":   {`{"warmPoolConfig":{"poolState":"Stopped"}}`, false},
		"template by ID and name":   {`{"launchTemplate":{"id":"lt-1","name":"n"}}`, false},
		"template and remoteAccess": {`{"launchTemplate":{"id":"lt-1"},"remoteAccess":{}}`, false},
		"disk size 0":               {`{"diskSize":0}`, false},
		"21 instance types":         {`{"instanceTypes":[` + strings.Join(slices.Repeat([]string{`"t3.medium"`}, 21), ",") + `]}`, false},
	} {
		var req CreateNodegroupRequest
		if err := errors.Join(json.Unmarshal([]byte(testNodes), &req), json.Unmarshal([]byte(tc.nodegroup), &req)); err != nil {
			t.Fatal(name, err)
		}

		if got := accepted(t, checkCreateNodegroup(&req)); got != tc.ok {
			t.Errorf("node group with %s: accepted = %t", name, got)
		}
	}
}
