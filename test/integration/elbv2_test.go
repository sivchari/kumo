//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

func newELBv2Client(t *testing.T) *elasticloadbalancingv2.Client {
	t.Helper()

	return elasticloadbalancingv2.NewFromConfig(awsConfig(t), func(o *elasticloadbalancingv2.Options) {
		o.BaseEndpoint = aws.String(testEndpoint())
	})
}

// assertELBv2 compares value with the golden file of the name, with every
// string of labels replaced by its label, so that the file says which resource
// each ARN names. Arrays are compared in order.
func assertELBv2(t *testing.T, name string, value any, labels map[string]string) {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}

	replacements := make([]string, 0, 2*len(labels))
	for raw, label := range labels {
		replacements = append(replacements, raw, label)
	}

	var labelled any
	if err := json.Unmarshal([]byte(strings.NewReplacer(replacements...).Replace(string(data))), &labelled); err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false), golden.WithIgnoreFields("ResultMetadata", "CreatedTime")).
		Assert(t.Name()+"_"+name, labelled)
}

// elbv2CodeOf returns the error code of err, which must be an API error.
func elbv2CodeOf(t *testing.T, err error) string {
	t.Helper()

	return pageSizeRefusalOf(t, err).Code
}

// createELBv2LoadBalancer creates an application load balancer that the test
// deletes, and returns its ARN.
func createELBv2LoadBalancer(t *testing.T, client *elasticloadbalancingv2.Client, in *elasticloadbalancingv2.CreateLoadBalancerInput) *string {
	t.Helper()

	out, err := client.CreateLoadBalancer(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	arn := out.LoadBalancers[0].LoadBalancerArn

	t.Cleanup(func() {
		// A test may leave the load balancer protected, which would leave it to
		// the next run under the same name.
		_, _ = client.ModifyLoadBalancerAttributes(context.Background(), &elasticloadbalancingv2.ModifyLoadBalancerAttributesInput{
			LoadBalancerArn: arn,
			Attributes:      []types.LoadBalancerAttribute{{Key: aws.String("deletion_protection.enabled"), Value: aws.String("false")}},
		})
		_, _ = client.DeleteLoadBalancer(context.Background(), &elasticloadbalancingv2.DeleteLoadBalancerInput{LoadBalancerArn: arn})
	})

	return arn
}

// createELBv2TargetGroup creates a target group that the test deletes, and
// returns its ARN. Create it before what forwards to it: cleanups run in
// reverse, and a group in use is not deleted.
func createELBv2TargetGroup(t *testing.T, client *elasticloadbalancingv2.Client, in *elasticloadbalancingv2.CreateTargetGroupInput) *string {
	t.Helper()

	out, err := client.CreateTargetGroup(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	arn := out.TargetGroups[0].TargetGroupArn

	t.Cleanup(func() {
		_, _ = client.DeleteTargetGroup(context.Background(), &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: arn})
	})

	return arn
}

// elbv2HTTPGroup is a target group that serves HTTP on port 80.
func elbv2HTTPGroup(name string) *elasticloadbalancingv2.CreateTargetGroupInput {
	return &elasticloadbalancingv2.CreateTargetGroupInput{
		Name:     aws.String(name),
		Protocol: types.ProtocolEnumHttp,
		Port:     aws.Int32(80),
		VpcId:    aws.String("vpc-12345678"),
	}
}

// elbv2Forward is the action that forwards to the target group.
func elbv2Forward(group *string) []types.Action {
	return []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}}
}

// checkELBv2Identity checks the values of a load balancer that differ from run
// to run, and adds their labels.
func checkELBv2Identity(t *testing.T, lb types.LoadBalancer, kind string, labels map[string]string) {
	t.Helper()

	name := aws.ToString(lb.LoadBalancerName)
	arn, dns, vpc := aws.ToString(lb.LoadBalancerArn), aws.ToString(lb.DNSName), aws.ToString(lb.VpcId)

	if want := ":loadbalancer/" + kind + "/" + name + "/"; !strings.Contains(arn, want) {
		t.Errorf("ARN %q does not contain %q", arn, want)
	}

	if !strings.HasPrefix(dns, name+"-") || !strings.HasSuffix(dns, ".elb.amazonaws.com") {
		t.Errorf("DNSName = %q", dns)
	}

	if !strings.HasPrefix(vpc, "vpc-") {
		t.Errorf("VpcId = %q", vpc)
	}

	if age := time.Since(aws.ToTime(lb.CreatedTime)); age < -time.Minute || age > time.Minute {
		t.Errorf("CreatedTime = %v, %v away from now", lb.CreatedTime, age)
	}

	labels[arn], labels[dns], labels[vpc] = name+" arn", name+" dns", name+" vpc"
}

func TestELBv2_LoadBalancers(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()

	const internal, public = "elb-internal", "elb-public"

	arns := map[string]*string{
		internal: createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
			Name:           aws.String(internal),
			Type:           types.LoadBalancerTypeEnumNetwork,
			Scheme:         types.LoadBalancerSchemeEnumInternal,
			IpAddressType:  types.IpAddressTypeDualstack,
			Subnets:        []string{"subnet-one", "subnet-two"},
			SecurityGroups: []string{"sg-one", "sg-two"},
		}),
		public: createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
			Name:    aws.String(public),
			Subnets: []string{"subnet-one", "subnet-two", "subnet-three"},
		}),
	}
	labels := map[string]string{}
	described := map[string]any{}

	for name, kind := range map[string]string{internal: "net", public: "app"} {
		out, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
			LoadBalancerArns: []string{aws.ToString(arns[name])},
		})
		if err != nil {
			t.Fatal(err)
		}

		for _, lb := range out.LoadBalancers {
			checkELBv2Identity(t, lb, kind, labels)
		}

		described[name] = out.LoadBalancers
	}

	assertELBv2(t, "describe", described, labels)

	_, err := client.CreateLoadBalancer(ctx, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name:    aws.String(public),
		Scheme:  types.LoadBalancerSchemeEnumInternal,
		Subnets: []string{"subnet-one", "subnet-two"},
	})
	if code := elbv2CodeOf(t, err); code != "DuplicateLoadBalancerName" {
		t.Errorf("creating a second %s: %s", public, code)
	}

	if _, err := client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{
		LoadBalancerArn: arns[internal],
	}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{Names: []string{internal}})
	if code := elbv2CodeOf(t, err); code != "LoadBalancerNotFound" {
		t.Errorf("describing the deleted load balancer: %s", code)
	}

	if _, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		Names: []string{public},
	}); err != nil {
		t.Errorf("the other load balancer is gone: %v", err)
	}
}

func TestELBv2_TargetGroups(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()

	createELBv2TargetGroup(t, client, &elasticloadbalancingv2.CreateTargetGroupInput{
		Name:                       aws.String("elb-tg-custom"),
		Protocol:                   types.ProtocolEnumHttps,
		Port:                       aws.Int32(8443),
		VpcId:                      aws.String("vpc-custom"),
		TargetType:                 types.TargetTypeEnumIp,
		HealthCheckProtocol:        types.ProtocolEnumHttp,
		HealthCheckPath:            aws.String("/ready"),
		HealthCheckIntervalSeconds: aws.Int32(17),
		HealthCheckTimeoutSeconds:  aws.Int32(7),
		HealthyThresholdCount:      aws.Int32(4),
		UnhealthyThresholdCount:    aws.Int32(6),
		Matcher:                    &types.Matcher{HttpCode: aws.String("200-299")},
	})
	http := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-tg-http"))
	createELBv2TargetGroup(t, client, &elasticloadbalancingv2.CreateTargetGroupInput{
		Name:     aws.String("elb-tg-https"),
		Protocol: types.ProtocolEnumHttps,
		Port:     aws.Int32(443),
		VpcId:    aws.String("vpc-12345678"),
	})

	byName, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		Names: []string{"elb-tg-custom", "elb-tg-http", "elb-tg-https"},
	})
	if err != nil {
		t.Fatal(err)
	}

	labels := map[string]string{}
	for _, group := range byName.TargetGroups {
		labels[aws.ToString(group.TargetGroupArn)] = aws.ToString(group.TargetGroupName) + " arn"
	}

	assertELBv2(t, "describe", byName.TargetGroups, labels)

	byArn, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		TargetGroupArns: []string{aws.ToString(http)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(byArn.TargetGroups) != 1 || aws.ToString(byArn.TargetGroups[0].TargetGroupName) != "elb-tg-http" {
		t.Errorf("describing one ARN returned %d target groups", len(byArn.TargetGroups))
	}

	_, err = client.CreateTargetGroup(ctx, &elasticloadbalancingv2.CreateTargetGroupInput{
		Name:     aws.String("elb-tg-http"),
		Protocol: types.ProtocolEnumHttp,
		Port:     aws.Int32(81),
		VpcId:    aws.String("vpc-12345678"),
	})
	if code := elbv2CodeOf(t, err); code != "DuplicateTargetGroupName" {
		t.Errorf("creating a second elb-tg-http: %s", code)
	}

	if _, err := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: http}); err != nil {
		t.Fatal(err)
	}

	_, err = client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{Names: []string{"elb-tg-http"}})
	if code := elbv2CodeOf(t, err); code != "TargetGroupNotFound" {
		t.Errorf("describing the deleted target group: %s", code)
	}
}

// Only what the protocol and the target type decide is checked here: the other
// defaults of these groups are not those of AWS.
func TestELBv2_TargetGroupsWithoutPath(t *testing.T) {
	client := newELBv2Client(t)
	checks := map[string]string{}

	for name, in := range map[string]*elasticloadbalancingv2.CreateTargetGroupInput{
		"tcp": {Protocol: types.ProtocolEnumTcp, Port: aws.Int32(5432), VpcId: aws.String("vpc-12345678")},
		// A Lambda target group is checked only when asked to be.
		"lambda":         {TargetType: types.TargetTypeEnumLambda},
		"lambda-checked": {TargetType: types.TargetTypeEnumLambda, HealthCheckEnabled: aws.Bool(true)},
	} {
		in.Name = aws.String("elb-tg-" + name)
		arn := createELBv2TargetGroup(t, client, in)

		out, err := client.DescribeTargetGroups(t.Context(), &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{aws.ToString(arn)},
		})
		if err != nil {
			t.Fatal(err)
		}

		group := out.TargetGroups[0]
		checks[name] = fmt.Sprintf("enabled=%t path=%q matcher=%t",
			aws.ToBool(group.HealthCheckEnabled), aws.ToString(group.HealthCheckPath), group.Matcher != nil)
	}

	golden.New(t).Assert(t.Name(), checks)
}

// elbv2Health returns the targets the health of the group reports, in the order
// given.
func elbv2Health(t *testing.T, client *elasticloadbalancingv2.Client, group *string, targets ...types.TargetDescription) []string {
	t.Helper()

	out, err := client.DescribeTargetHealth(t.Context(), &elasticloadbalancingv2.DescribeTargetHealthInput{
		TargetGroupArn: group,
		Targets:        targets,
	})
	if err != nil {
		t.Fatal(err)
	}

	lines := make([]string, 0, len(out.TargetHealthDescriptions))
	for _, d := range out.TargetHealthDescriptions {
		line := fmt.Sprintf("%s port=%d zone=%s %s", aws.ToString(d.Target.Id),
			aws.ToInt32(d.Target.Port), aws.ToString(d.Target.AvailabilityZone), d.TargetHealth.State)
		if d.TargetHealth.Reason != "" {
			line += fmt.Sprintf(" %s: %s", d.TargetHealth.Reason, aws.ToString(d.TargetHealth.Description))
		}

		lines = append(lines, line)
	}

	return lines
}

func TestELBv2_TargetHealth(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	group := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-tg-health"))
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("elb-health"), Subnets: []string{"subnet-one", "subnet-two"},
	})

	// A target of a group that no load balancer uses is not checked.
	listener, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, Protocol: types.ProtocolEnumHttp, Port: aws.Int32(80), DefaultActions: elbv2Forward(group),
	})
	if err != nil {
		t.Fatal(err)
	}

	first := types.TargetDescription{Id: aws.String("10.0.0.1"), Port: aws.Int32(80)}
	second := types.TargetDescription{Id: aws.String("10.0.0.2"), Port: aws.Int32(8080), AvailabilityZone: aws.String("all")}
	register := func(targets ...types.TargetDescription) {
		t.Helper()

		if _, err := client.RegisterTargets(ctx, &elasticloadbalancingv2.RegisterTargetsInput{
			TargetGroupArn: group, Targets: targets,
		}); err != nil {
			t.Fatal(err)
		}
	}
	states := map[string][]string{"1 empty": elbv2Health(t, client, group)}

	register(first, second)
	register(first)

	states["2 registered twice"] = elbv2Health(t, client, group)
	states["3 asked"] = elbv2Health(t, client, group,
		second,
		types.TargetDescription{Id: second.Id, Port: aws.Int32(9)},
		types.TargetDescription{Id: aws.String("10.0.0.3"), Port: aws.Int32(80)},
	)

	if _, err := client.DeregisterTargets(ctx, &elasticloadbalancingv2.DeregisterTargetsInput{
		TargetGroupArn: group, Targets: []types.TargetDescription{{Id: first.Id}},
	}); err != nil {
		t.Fatal(err)
	}

	states["4 one deregistered"] = elbv2Health(t, client, group)

	// The same ID on another port is another target, and one registered without a
	// port has that of the group.
	register(types.TargetDescription{Id: second.Id}, first)

	states["5 same ID twice"] = elbv2Health(t, client, group)

	if _, err := client.DeregisterTargets(ctx, &elasticloadbalancingv2.DeregisterTargetsInput{
		TargetGroupArn: group, Targets: []types.TargetDescription{second},
	}); err != nil {
		t.Fatal(err)
	}

	states["6 one port deregistered"] = elbv2Health(t, client, group)

	if _, err := client.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{
		ListenerArn: listener.Listeners[0].ListenerArn,
	}); err != nil {
		t.Fatal(err)
	}

	states["7 group out of use"] = elbv2Health(t, client, group)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), states)

	missing := aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:targetgroup/elb-missing/0000000000000000")
	_, registerErr := client.RegisterTargets(ctx, &elasticloadbalancingv2.RegisterTargetsInput{
		TargetGroupArn: missing, Targets: []types.TargetDescription{first},
	})
	_, deregisterErr := client.DeregisterTargets(ctx, &elasticloadbalancingv2.DeregisterTargetsInput{
		TargetGroupArn: missing, Targets: []types.TargetDescription{first},
	})
	_, healthErr := client.DescribeTargetHealth(ctx, &elasticloadbalancingv2.DescribeTargetHealthInput{TargetGroupArn: missing})

	for call, err := range map[string]error{"register": registerErr, "deregister": deregisterErr, "health": healthErr} {
		if code := elbv2CodeOf(t, err); code != "TargetGroupNotFound" {
			t.Errorf("%s on a missing target group: %s", call, code)
		}
	}
}

// elbv2Listeners returns the listeners of the ARNs or of the load balancer.
func elbv2Listeners(t *testing.T, client *elasticloadbalancingv2.Client, in *elasticloadbalancingv2.DescribeListenersInput) []types.Listener {
	t.Helper()

	out, err := client.DescribeListeners(t.Context(), in)
	if err != nil {
		t.Fatal(err)
	}

	return out.Listeners
}

// elbv2ListenerFixture is two load balancers, the first with listeners on ports
// 80 and 81, the second with one on port 53.
type elbv2ListenerFixture struct {
	app, net           *string
	weighted, plain    *string
	datagram           *string
	blue, green, dns   *string
	actionsOfListeners *string
	labels             map[string]string
}

func newELBv2ListenerFixture(t *testing.T, client *elasticloadbalancingv2.Client) elbv2ListenerFixture {
	t.Helper()

	fixture := elbv2ListenerFixture{
		blue:  createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-ln-blue")),
		green: createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-ln-green")),
		dns: createELBv2TargetGroup(t, client, &elasticloadbalancingv2.CreateTargetGroupInput{
			Name: aws.String("elb-ln-dns"), Protocol: types.ProtocolEnumTcpUdp, Port: aws.Int32(53),
			VpcId: aws.String("vpc-12345678"),
		}),
		app: createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
			Name: aws.String("elb-ln-app"), Subnets: []string{"subnet-one", "subnet-two"},
		}),
		net: createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
			Name: aws.String("elb-ln-net"), Subnets: []string{"subnet-one"}, Type: types.LoadBalancerTypeEnumNetwork,
		}),
	}

	listen := func(lb *string, protocol types.ProtocolEnum, port int32, actions []types.Action, certificates ...types.Certificate) *string {
		t.Helper()

		out, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: lb, Protocol: protocol, Port: aws.Int32(port), DefaultActions: actions, Certificates: certificates,
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.Listeners[0].ListenerArn
	}

	fixture.weighted = listen(fixture.app, types.ProtocolEnumHttp, 80, []types.Action{{
		Type:  types.ActionTypeEnumForward,
		Order: aws.Int32(5),
		ForwardConfig: &types.ForwardActionConfig{
			TargetGroups: []types.TargetGroupTuple{
				{TargetGroupArn: fixture.blue, Weight: aws.Int32(999)},
				{TargetGroupArn: fixture.green, Weight: aws.Int32(0)},
			},
			TargetGroupStickinessConfig: &types.TargetGroupStickinessConfig{
				Enabled: aws.Bool(true), DurationSeconds: aws.Int32(600),
			},
		},
	}})
	fixture.plain = listen(fixture.app, types.ProtocolEnumHttp, 81, elbv2Forward(fixture.blue))
	fixture.datagram = listen(fixture.net, types.ProtocolEnumTcpUdp, 53, elbv2Forward(fixture.dns))
	// Authenticate actions need an HTTPS listener.
	fixture.actionsOfListeners = listen(fixture.app, types.ProtocolEnumHttps, 82, []types.Action{
		{
			Type:  types.ActionTypeEnumAuthenticateOidc,
			Order: aws.Int32(1),
			AuthenticateOidcConfig: &types.AuthenticateOidcActionConfig{
				Issuer:                aws.String("https://issuer.example.com"),
				AuthorizationEndpoint: aws.String("https://issuer.example.com/authorize"),
				TokenEndpoint:         aws.String("https://issuer.example.com/token"),
				UserInfoEndpoint:      aws.String("https://issuer.example.com/userinfo"),
				ClientId:              aws.String("client"),
				ClientSecret:          aws.String("secret"),
			},
		},
		{Type: types.ActionTypeEnumForward, Order: aws.Int32(2), TargetGroupArn: fixture.blue},
	}, types.Certificate{CertificateArn: aws.String("arn:aws:acm:us-east-1:000000000000:certificate/elb-ln")})

	fixture.labels = map[string]string{
		aws.ToString(fixture.app): "app", aws.ToString(fixture.net): "net",
		aws.ToString(fixture.blue): "blue", aws.ToString(fixture.green): "green", aws.ToString(fixture.dns): "dns",
		aws.ToString(fixture.weighted): "port80", aws.ToString(fixture.plain): "port81",
		aws.ToString(fixture.datagram): "port53", aws.ToString(fixture.actionsOfListeners): "port82",
	}

	return fixture
}

func (f elbv2ListenerFixture) listenersOf(arns ...*string) *elasticloadbalancingv2.DescribeListenersInput {
	in := &elasticloadbalancingv2.DescribeListenersInput{}
	for _, arn := range arns {
		in.ListenerArns = append(in.ListenerArns, aws.ToString(arn))
	}

	return in
}

func TestELBv2_Listeners(t *testing.T) {
	client := newELBv2Client(t)
	f := newELBv2ListenerFixture(t, client)

	assertELBv2(t, "weighted", elbv2Listeners(t, client, f.listenersOf(f.weighted)), f.labels)

	prefix := strings.Replace(aws.ToString(f.app), ":loadbalancer/", ":listener/", 1) + "/"
	if arn := aws.ToString(f.weighted); !strings.HasPrefix(arn, prefix) {
		t.Errorf("listener ARN %q does not start with %q", arn, prefix)
	}

	var ofApp []int32
	for _, listener := range elbv2Listeners(t, client, &elasticloadbalancingv2.DescribeListenersInput{LoadBalancerArn: f.app}) {
		ofApp = append(ofApp, aws.ToInt32(listener.Port))
	}

	var actions []string
	for _, action := range elbv2Listeners(t, client, f.listenersOf(f.actionsOfListeners))[0].DefaultActions {
		actions = append(actions, fmt.Sprintf("%s %d", action.Type, aws.ToInt32(action.Order)))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name()+"_others", map[string]any{
		"ports of app":    ofApp,
		"several actions": actions,
	})
}

// Each call of ModifyListener names one setting, and the others stay.
func TestELBv2_ModifyListener(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	f := newELBv2ListenerFixture(t, client)
	modify := func(in *elasticloadbalancingv2.ModifyListenerInput) {
		t.Helper()

		if _, err := client.ModifyListener(ctx, in); err != nil {
			t.Fatal(err)
		}
	}

	modify(&elasticloadbalancingv2.ModifyListenerInput{ListenerArn: f.weighted, Port: aws.Int32(8080)})
	modify(&elasticloadbalancingv2.ModifyListenerInput{ListenerArn: f.datagram, Protocol: types.ProtocolEnumUdp})
	modify(&elasticloadbalancingv2.ModifyListenerInput{ListenerArn: f.plain, DefaultActions: elbv2Forward(f.green)})

	modified := map[string]any{}
	for _, arn := range []*string{f.weighted, f.datagram, f.plain} {
		modified[f.labels[aws.ToString(arn)]] = elbv2Listeners(t, client, f.listenersOf(arn))
	}

	assertELBv2(t, "modified", modified, f.labels)
}

func TestELBv2_DeleteListeners(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	f := newELBv2ListenerFixture(t, client)
	gone := func(arn *string) {
		t.Helper()

		_, err := client.DescribeListeners(ctx, f.listenersOf(arn))
		if code := elbv2CodeOf(t, err); code != "ListenerNotFound" {
			t.Errorf("describing %s: %s", f.labels[aws.ToString(arn)], code)
		}
	}
	deleteListener := func() error {
		_, err := client.DeleteListener(ctx, &elasticloadbalancingv2.DeleteListenerInput{ListenerArn: f.plain})

		return err
	}

	if err := deleteListener(); err != nil {
		t.Fatal(err)
	}

	gone(f.plain)

	err := deleteListener()
	if code := elbv2CodeOf(t, err); code != "ListenerNotFound" {
		t.Errorf("deleting a deleted listener: %s", code)
	}

	// The SDK retries a server error, which a refusal must not be.
	var response *awshttp.ResponseError
	if !errors.As(err, &response) || response.HTTPStatusCode() != 400 {
		t.Errorf("a refusal answered %v", err)
	}

	if _, err := client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{
		LoadBalancerArn: f.app,
	}); err != nil {
		t.Fatal(err)
	}

	gone(f.weighted)
	elbv2Listeners(t, client, f.listenersOf(f.datagram))

	_, err = client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: f.app, Protocol: types.ProtocolEnumHttp, Port: aws.Int32(80), DefaultActions: elbv2Forward(f.blue),
	})
	if code := elbv2CodeOf(t, err); code != "LoadBalancerNotFound" {
		t.Errorf("listening on a deleted load balancer: %s", code)
	}
}

// elbv2RuleFixture is a listener with three rules, created in the order of the
// priorities 30, 4 and 200.
type elbv2RuleFixture struct {
	listener      *string
	blue, green   *string
	thirty        *string
	four          *string
	twoHundred    *string
	labels        map[string]string
	createdFields []string
}

func newELBv2RuleFixture(t *testing.T, client *elasticloadbalancingv2.Client) elbv2RuleFixture {
	t.Helper()

	blue := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-rule-blue"))
	green := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-rule-green"))
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("elb-rule"), Subnets: []string{"subnet-one", "subnet-two"},
	})

	out, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, Protocol: types.ProtocolEnumHttp, Port: aws.Int32(80), DefaultActions: elbv2Forward(blue),
	})
	if err != nil {
		t.Fatal(err)
	}

	fixture := elbv2RuleFixture{listener: out.Listeners[0].ListenerArn, blue: blue, green: green}

	rule := func(priority int32, actions []types.Action, conditions ...types.RuleCondition) *string {
		t.Helper()

		out, err := client.CreateRule(t.Context(), &elasticloadbalancingv2.CreateRuleInput{
			ListenerArn: fixture.listener, Priority: aws.Int32(priority), Actions: actions, Conditions: conditions,
		})
		if err != nil {
			t.Fatal(err)
		}

		fixture.createdFields = append(fixture.createdFields, fmt.Sprintf("%s %d conditions",
			aws.ToString(out.Rules[0].Priority), len(out.Rules[0].Conditions)))

		return out.Rules[0].RuleArn
	}

	fixture.thirty = rule(30, elbv2Forward(green), types.RuleCondition{
		Field:             aws.String("path-pattern"),
		PathPatternConfig: &types.PathPatternConditionConfig{Values: []string{"/b", "/a"}},
	})
	fixture.four = rule(4, []types.Action{{
		Type: types.ActionTypeEnumForward,
		ForwardConfig: &types.ForwardActionConfig{TargetGroups: []types.TargetGroupTuple{
			{TargetGroupArn: blue, Weight: aws.Int32(1)},
			{TargetGroupArn: green, Weight: aws.Int32(3)},
		}},
	}}, types.RuleCondition{Field: aws.String("host-header"), Values: []string{"api.example.com"}})
	fixture.twoHundred = rule(200, elbv2Forward(green),
		types.RuleCondition{
			Field:          aws.String("source-ip"),
			SourceIpConfig: &types.SourceIpConditionConfig{Values: []string{"10.0.0.0/8"}},
		},
		types.RuleCondition{
			Field:                   aws.String("http-request-method"),
			HttpRequestMethodConfig: &types.HttpRequestMethodConditionConfig{Values: []string{"PUT"}},
		},
	)

	fixture.labels = map[string]string{
		aws.ToString(blue): "blue", aws.ToString(green): "green",
		aws.ToString(fixture.thirty): "rule30", aws.ToString(fixture.four): "rule4",
		aws.ToString(fixture.twoHundred): "rule200",
	}

	return fixture
}

// elbv2ConditionValues returns the values of the typed configuration of the
// condition, which is what Terraform reads back.
func elbv2ConditionValues(c types.RuleCondition) []string {
	switch {
	case c.PathPatternConfig != nil:
		return append([]string{"path"}, c.PathPatternConfig.Values...)
	case c.HostHeaderConfig != nil:
		return append([]string{"host"}, c.HostHeaderConfig.Values...)
	case c.SourceIpConfig != nil:
		return append([]string{"source"}, c.SourceIpConfig.Values...)
	case c.HttpRequestMethodConfig != nil:
		return append([]string{"method"}, c.HttpRequestMethodConfig.Values...)
	default:
		return nil
	}
}

// elbv2RuleLine is a rule as one line: its priority, conditions and actions.
func (f elbv2RuleFixture) elbv2RuleLine(rule types.Rule) string {
	var b strings.Builder

	fmt.Fprintf(&b, "%s default=%t", aws.ToString(rule.Priority), aws.ToBool(rule.IsDefault))

	for _, c := range rule.Conditions {
		fmt.Fprintf(&b, " if %s %v", aws.ToString(c.Field), elbv2ConditionValues(c))

		// Host and path conditions repeat their values outside the configuration.
		if c.PathPatternConfig != nil || c.HostHeaderConfig != nil {
			fmt.Fprintf(&b, " %v", c.Values)
		}
	}

	for _, action := range rule.Actions {
		fmt.Fprintf(&b, " then %s %s", action.Type, f.labels[aws.ToString(action.TargetGroupArn)])

		if action.ForwardConfig != nil {
			for _, group := range action.ForwardConfig.TargetGroups {
				fmt.Fprintf(&b, "%s:%d ", f.labels[aws.ToString(group.TargetGroupArn)], aws.ToInt32(group.Weight))
			}
		}
	}

	return b.String()
}

func (f elbv2RuleFixture) lines(rules []types.Rule) []string {
	lines := make([]string, 0, len(rules))
	for _, rule := range rules {
		lines = append(lines, f.elbv2RuleLine(rule))
	}

	return lines
}

// rules returns the rules of the listener as lines.
func (f elbv2RuleFixture) rules(t *testing.T, client *elasticloadbalancingv2.Client) []string {
	t.Helper()

	out, err := client.DescribeRules(t.Context(), &elasticloadbalancingv2.DescribeRulesInput{ListenerArn: f.listener})
	if err != nil {
		t.Fatal(err)
	}

	return f.lines(out.Rules)
}

func TestELBv2_Rules(t *testing.T) {
	client := newELBv2Client(t)
	f := newELBv2RuleFixture(t, client)
	prefix := strings.Replace(aws.ToString(f.listener), ":listener/", ":listener-rule/", 1) + "/"

	if arn := aws.ToString(f.four); !strings.HasPrefix(arn, prefix) {
		t.Errorf("rule ARN %q does not start with %q", arn, prefix)
	}

	one, err := client.DescribeRules(t.Context(), &elasticloadbalancingv2.DescribeRulesInput{
		RuleArns: []string{aws.ToString(f.four)},
	})
	if err != nil {
		t.Fatal(err)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), map[string]any{
		"created":     f.createdFields,
		"by listener": f.rules(t, client),
		"by ARN":      f.lines(one.Rules),
	})
}

func TestELBv2_ChangeRules(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	f := newELBv2RuleFixture(t, client)
	states := map[string][]string{}

	// Each call of ModifyRule names one of the two, and the other stays.
	if _, err := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn:    f.thirty,
		Conditions: []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{"/changed"}}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{
		RuleArn: f.four,
		Actions: elbv2Forward(f.green),
	}); err != nil {
		t.Fatal(err)
	}

	states["1 modified"] = f.rules(t, client)

	set, err := client.SetRulePriorities(ctx, &elasticloadbalancingv2.SetRulePrioritiesInput{
		RulePriorities: []types.RulePriorityPair{
			{RuleArn: f.four, Priority: aws.Int32(300)},
			{RuleArn: f.twoHundred, Priority: aws.Int32(5)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(set.Rules) != 2 {
		t.Errorf("SetRulePriorities returned %d rules, want 2", len(set.Rules))
	}

	states["2 priorities set"] = f.rules(t, client)

	deleteRule := func() error {
		_, err := client.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{RuleArn: f.four})

		return err
	}

	// The rule created second, between the two others.
	if err := deleteRule(); err != nil {
		t.Fatal(err)
	}

	states["3 one deleted"] = f.rules(t, client)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), states)

	missing := aws.String(aws.ToString(f.four))
	_, modifyErr := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{RuleArn: missing, Actions: elbv2Forward(f.blue)})
	_, prioritiesErr := client.SetRulePriorities(ctx, &elasticloadbalancingv2.SetRulePrioritiesInput{
		RulePriorities: []types.RulePriorityPair{{RuleArn: missing, Priority: aws.Int32(7)}},
	})

	for call, err := range map[string]error{"delete": deleteRule(), "modify": modifyErr, "set priority": prioritiesErr} {
		if code := elbv2CodeOf(t, err); code != "RuleNotFound" {
			t.Errorf("%s of a deleted rule: %s", call, code)
		}
	}

	unknown := aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:listener/app/elb-missing/0/0")
	_, createErr := client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
		ListenerArn: unknown, Priority: aws.Int32(1), Actions: elbv2Forward(f.blue),
		Conditions: []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{"/x"}}},
	})
	_, describeErr := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{ListenerArn: unknown})

	for call, err := range map[string]error{"create": createErr, "describe": describeErr} {
		if code := elbv2CodeOf(t, err); code != "ListenerNotFound" {
			t.Errorf("%s on a missing listener: %s", call, code)
		}
	}
}

// elbv2Attributes returns attributes as "key=value" lines.
func elbv2Attributes[T any](attributes []T, pair func(T) (*string, *string)) []string {
	lines := make([]string, 0, len(attributes))

	for _, attribute := range attributes {
		key, value := pair(attribute)
		lines = append(lines, aws.ToString(key)+"="+aws.ToString(value))
	}

	return lines
}

func elbv2LoadBalancerAttribute(a types.LoadBalancerAttribute) (*string, *string) {
	return a.Key, a.Value
}

func elbv2TargetGroupAttribute(a types.TargetGroupAttribute) (*string, *string) {
	return a.Key, a.Value
}

func TestELBv2_LoadBalancerAttributes(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	arn := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("elb-attributes"), Subnets: []string{"subnet-one", "subnet-two"},
	})
	read := func() []string {
		t.Helper()

		out, err := client.DescribeLoadBalancerAttributes(ctx, &elasticloadbalancingv2.DescribeLoadBalancerAttributesInput{
			LoadBalancerArn: arn,
		})
		if err != nil {
			t.Fatal(err)
		}

		return elbv2Attributes(out.Attributes, elbv2LoadBalancerAttribute)
	}
	modify := func(attributes ...types.LoadBalancerAttribute) []string {
		t.Helper()

		out, err := client.ModifyLoadBalancerAttributes(ctx, &elasticloadbalancingv2.ModifyLoadBalancerAttributesInput{
			LoadBalancerArn: arn, Attributes: attributes,
		})
		if err != nil {
			t.Fatal(err)
		}

		return elbv2Attributes(out.Attributes, elbv2LoadBalancerAttribute)
	}
	states := map[string][]string{"1 default": read()}

	modify(
		types.LoadBalancerAttribute{Key: aws.String("deletion_protection.enabled"), Value: aws.String("true")},
		types.LoadBalancerAttribute{Key: aws.String("idle_timeout.timeout_seconds"), Value: aws.String("120")},
	)
	states["2 answer to a second change"] = modify(
		types.LoadBalancerAttribute{Key: aws.String("access_logs.s3.bucket"), Value: aws.String("logs")},
	)
	states["3 read back"] = read()

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), states)

	missing := aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/elb-missing/0")
	_, describeErr := client.DescribeLoadBalancerAttributes(ctx, &elasticloadbalancingv2.DescribeLoadBalancerAttributesInput{
		LoadBalancerArn: missing,
	})

	if code := elbv2CodeOf(t, describeErr); code != "LoadBalancerNotFound" {
		t.Errorf("attributes of a missing load balancer: %s", code)
	}
}

func TestELBv2_TargetGroupAttributes(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	arn := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-tg-attributes"))
	read := func() []string {
		t.Helper()

		out, err := client.DescribeTargetGroupAttributes(ctx, &elasticloadbalancingv2.DescribeTargetGroupAttributesInput{
			TargetGroupArn: arn,
		})
		if err != nil {
			t.Fatal(err)
		}

		return elbv2Attributes(out.Attributes, elbv2TargetGroupAttribute)
	}
	states := map[string][]string{"1 default": read()}

	if _, err := client.ModifyTargetGroupAttributes(ctx, &elasticloadbalancingv2.ModifyTargetGroupAttributesInput{
		TargetGroupArn: arn,
		Attributes: []types.TargetGroupAttribute{
			{Key: aws.String("deregistration_delay.timeout_seconds"), Value: aws.String("60")},
			{Key: aws.String("stickiness.enabled"), Value: aws.String("true")},
		},
	}); err != nil {
		t.Fatal(err)
	}

	states["2 read back"] = read()

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), states)
}

// The AWS provider of Terraform reads both on every refresh, although kumo
// keeps no reserved capacity.
func TestELBv2_RefreshReads(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	f := newELBv2ListenerFixture(t, client)

	if _, err := client.DescribeListenerAttributes(ctx, &elasticloadbalancingv2.DescribeListenerAttributesInput{
		ListenerArn: f.plain,
	}); err != nil {
		t.Errorf("DescribeListenerAttributes: %v", err)
	}

	out, err := client.DescribeCapacityReservation(ctx, &elasticloadbalancingv2.DescribeCapacityReservationInput{
		LoadBalancerArn: f.app,
	})
	if err != nil {
		t.Fatal(err)
	}

	// A reservation of no units is a difference on every plan.
	if out.MinimumLoadBalancerCapacity != nil {
		t.Errorf("MinimumLoadBalancerCapacity = %+v", out.MinimumLoadBalancerCapacity)
	}
}

// elbv2Tags returns the tags of each resource, named by its label, in the order
// asked for.
func elbv2Tags(t *testing.T, client *elasticloadbalancingv2.Client, arns []string, labels map[string]string) []string {
	t.Helper()

	out, err := client.DescribeTags(t.Context(), &elasticloadbalancingv2.DescribeTagsInput{ResourceArns: arns})
	if err != nil {
		t.Fatal(err)
	}

	lines := make([]string, 0, len(out.TagDescriptions))

	for _, description := range out.TagDescriptions {
		line := labels[aws.ToString(description.ResourceArn)] + ":"
		for _, tag := range description.Tags {
			line += " " + aws.ToString(tag.Key) + "=" + aws.ToString(tag.Value)
		}

		lines = append(lines, line)
	}

	return lines
}

func elbv2Tag(key, value string) types.Tag {
	return types.Tag{Key: aws.String(key), Value: aws.String(value)}
}

// elbv2Tagged creates one resource of each kind with tags, and returns their
// ARNs: load balancer, target group, listener and rule.
func elbv2Tagged(t *testing.T, client *elasticloadbalancingv2.Client) ([]string, map[string]string) {
	t.Helper()

	// Values that look like numbers and booleans stay strings.
	tags := []types.Tag{elbv2Tag("build", "007"), elbv2Tag("live", "true")}
	groupInput := elbv2HTTPGroup("elb-tags")
	groupInput.Tags = tags
	group := createELBv2TargetGroup(t, client, groupInput)
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("elb-tags"), Subnets: []string{"subnet-one", "subnet-two"}, Tags: tags,
	})

	listener, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, Protocol: types.ProtocolEnumHttp, Port: aws.Int32(80),
		DefaultActions: elbv2Forward(group), Tags: tags,
	})
	if err != nil {
		t.Fatal(err)
	}

	rule, err := client.CreateRule(t.Context(), &elasticloadbalancingv2.CreateRuleInput{
		ListenerArn: listener.Listeners[0].ListenerArn, Priority: aws.Int32(1), Actions: elbv2Forward(group),
		Conditions: []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{"/x"}}}, Tags: tags,
	})
	if err != nil {
		t.Fatal(err)
	}

	arns := []string{
		aws.ToString(lb), aws.ToString(group),
		aws.ToString(listener.Listeners[0].ListenerArn), aws.ToString(rule.Rules[0].RuleArn),
	}

	return arns, map[string]string{arns[0]: "load balancer", arns[1]: "target group", arns[2]: "listener", arns[3]: "rule"}
}

func TestELBv2_Tags(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	arns, labels := elbv2Tagged(t, client)
	states := map[string][]string{"1 created": elbv2Tags(t, client, arns, labels)}
	add := func(arns []string, tags ...types.Tag) error {
		_, err := client.AddTags(ctx, &elasticloadbalancingv2.AddTagsInput{ResourceArns: arns, Tags: tags})

		return err
	}

	if err := add(arns, elbv2Tag("live", "no"), elbv2Tag("team", "web")); err != nil {
		t.Fatal(err)
	}

	states["2 added"] = elbv2Tags(t, client, arns, labels)

	if _, err := client.RemoveTags(ctx, &elasticloadbalancingv2.RemoveTagsInput{
		ResourceArns: arns, TagKeys: []string{"build", "team"},
	}); err != nil {
		t.Fatal(err)
	}

	if code := elbv2CodeOf(t, add(arns, elbv2Tag("twice", "a"), elbv2Tag("twice", "b"))); code != "DuplicateTagKeys" {
		t.Errorf("adding a key twice: %s", code)
	}

	states["3 removed"] = elbv2Tags(t, client, arns, labels)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), states)

	const account = "arn:aws:elasticloadbalancing:us-east-1:000000000000:"

	missing := map[string]string{
		account + "loadbalancer/app/elb-missing/0":    "LoadBalancerNotFound",
		account + "targetgroup/elb-missing/0":         "TargetGroupNotFound",
		account + "listener/app/elb-missing/0/0":      "ListenerNotFound",
		account + "listener-rule/app/elb-missing/0/0": "RuleNotFound",
	}
	for arn, want := range missing {
		_, err := client.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{ResourceArns: []string{arn}})
		if code := elbv2CodeOf(t, err); code != want {
			t.Errorf("tags of %s: %s, want %s", arn, code, want)
		}
	}
}

// A resource takes 50 tags, and a call that would exceed that adds none.
func TestELBv2_TagLimit(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	full := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-tag-full"))
	empty := createELBv2TargetGroup(t, client, elbv2HTTPGroup("elb-tag-empty"))
	add := func(tags []types.Tag, groups ...*string) error {
		arns := make([]string, 0, len(groups))
		for _, group := range groups {
			arns = append(arns, aws.ToString(group))
		}

		_, err := client.AddTags(ctx, &elasticloadbalancingv2.AddTagsInput{ResourceArns: arns, Tags: tags})

		return err
	}

	tags := make([]types.Tag, 50)
	for i := range tags {
		tags[i] = elbv2Tag(fmt.Sprintf("key-%d", i), "v")
	}

	if err := add(tags, full); err != nil {
		t.Fatalf("adding 50 tags: %v", err)
	}

	if err := add([]types.Tag{elbv2Tag("key-0", "new")}, full); err != nil {
		t.Errorf("changing a tag at the limit: %v", err)
	}

	if code := elbv2CodeOf(t, add([]types.Tag{elbv2Tag("one-more", "v")}, empty, full)); code != "TooManyTags" {
		t.Errorf("adding a 51st tag: %s", code)
	}

	labels := map[string]string{aws.ToString(empty): "empty"}
	golden.New(t).Assert(t.Name(), elbv2Tags(t, client, []string{aws.ToString(empty)}, labels))
}
