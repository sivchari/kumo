//go:build integration

package integration

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2"
	"github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2/types"
	"github.com/sivchari/golden"
)

// elbv2Reported returns v as JSON values without the members that are null.
func elbv2Reported(t *testing.T, v any) any {
	t.Helper()

	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}

	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}

	return elbv2WithoutNulls(out)
}

func elbv2WithoutNulls(v any) any {
	switch value := v.(type) {
	case map[string]any:
		for key, member := range value {
			if member == nil {
				delete(value, key)
			} else {
				value[key] = elbv2WithoutNulls(member)
			}
		}
	case []any:
		for i := range value {
			value[i] = elbv2WithoutNulls(value[i])
		}
	}

	return v
}

// elbv2Listener makes a listener on a new load balancer and target group, and
// returns the input for more of them.
func elbv2Listener(t *testing.T, client *elasticloadbalancingv2.Client, name string) (lb, group *string) {
	t.Helper()

	lb = createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String(name), Subnets: []string{"subnet-one", "subnet-two"},
	})
	group = createELBv2TargetGroup(t, client, elbv2HTTPGroup(name))

	return lb, group
}

// Every action type reads back with what it was given, or the default of it.
func TestELBv2_ActionTypes(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "actions")
	forward := types.Action{Type: types.ActionTypeEnumForward, TargetGroupArn: group, Order: aws.Int32(2)}
	certificates := []types.Certificate{{CertificateArn: aws.String("arn:aws:acm:us-east-1:000000000000:certificate/a")}}

	inputs := []*elasticloadbalancingv2.CreateListenerInput{
		{
			Port: aws.Int32(80), Protocol: types.ProtocolEnumHttp,
			DefaultActions: []types.Action{{
				Type: types.ActionTypeEnumRedirect,
				RedirectConfig: &types.RedirectActionConfig{
					Protocol: aws.String("HTTPS"), Port: aws.String("443"),
					StatusCode: types.RedirectActionStatusCodeEnumHttp301,
				},
			}},
		},
		{
			Port: aws.Int32(81), Protocol: types.ProtocolEnumHttp,
			DefaultActions: []types.Action{{
				Type: types.ActionTypeEnumFixedResponse,
				FixedResponseConfig: &types.FixedResponseActionConfig{
					StatusCode: aws.String("503"), ContentType: aws.String("text/plain"), MessageBody: aws.String("down"),
				},
			}},
		},
		{
			Port: aws.Int32(443), Protocol: types.ProtocolEnumHttps, Certificates: certificates,
			DefaultActions: []types.Action{{
				Type: types.ActionTypeEnumAuthenticateOidc, Order: aws.Int32(1),
				AuthenticateOidcConfig: &types.AuthenticateOidcActionConfig{
					Issuer:                           aws.String("https://idp.example.com"),
					AuthorizationEndpoint:            aws.String("https://idp.example.com/authorize"),
					TokenEndpoint:                    aws.String("https://idp.example.com/token"),
					UserInfoEndpoint:                 aws.String("https://idp.example.com/userinfo"),
					ClientId:                         aws.String("client"),
					ClientSecret:                     aws.String("secret"),
					AuthenticationRequestExtraParams: map[string]string{"prompt": "login", "display": "page"},
					SessionTimeout:                   aws.Int64(3600),
				},
			}, forward},
		},
		{
			Port: aws.Int32(444), Protocol: types.ProtocolEnumHttps, Certificates: certificates,
			DefaultActions: []types.Action{{
				Type: types.ActionTypeEnumAuthenticateCognito, Order: aws.Int32(1),
				AuthenticateCognitoConfig: &types.AuthenticateCognitoActionConfig{
					UserPoolArn:              aws.String("arn:aws:cognito-idp:us-east-1:000000000000:userpool/pool"),
					UserPoolClientId:         aws.String("client"),
					UserPoolDomain:           aws.String("sign-in"),
					OnUnauthenticatedRequest: types.AuthenticateCognitoActionConditionalBehaviorEnumDeny,
					Scope:                    aws.String("openid email"),
					SessionCookieName:        aws.String("session"),
				},
			}, forward},
		},
		{
			Port: aws.Int32(445), Protocol: types.ProtocolEnumHttps, Certificates: certificates,
			DefaultActions: []types.Action{{
				Type: types.ActionTypeEnumJwtValidation, Order: aws.Int32(1),
				JwtValidationConfig: &types.JwtValidationActionConfig{
					Issuer:       aws.String("https://idp.example.com"),
					JwksEndpoint: aws.String("https://idp.example.com/keys"),
					AdditionalClaims: []types.JwtValidationActionAdditionalClaim{{
						Format: types.JwtValidationActionAdditionalClaimFormatEnumStringArray,
						Name:   aws.String("aud"), Values: []string{"one", "two"},
					}},
				},
			}, forward},
		},
	}

	for _, input := range inputs {
		input.LoadBalancerArn = lb
		if _, err := client.CreateListener(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.DescribeListeners(ctx, &elasticloadbalancingv2.DescribeListenersInput{LoadBalancerArn: lb})
	if err != nil {
		t.Fatal(err)
	}

	actions := map[string]any{}
	for _, listener := range out.Listeners {
		actions[fmt.Sprint(aws.ToInt32(listener.Port))] = elbv2Reported(t, listener.DefaultActions)
	}

	golden.New(t, golden.WithIgnoreFields("TargetGroupArn"), golden.WithIgnoreOrder(false)).Assert(t.Name(), actions)
}

// Every condition of a rule reads back whole.
func TestELBv2_ConditionTypes(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "conditions")
	forward := []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}}

	listener, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, Port: aws.Int32(80), Protocol: types.ProtocolEnumHttp, DefaultActions: forward,
	})
	if err != nil {
		t.Fatal(err)
	}

	rules := [][]types.RuleCondition{
		{
			{Field: aws.String("http-header"), HttpHeaderConfig: &types.HttpHeaderConditionConfig{
				HttpHeaderName: aws.String("X-Environment"), Values: []string{"blue", "123"},
			}},
			{Field: aws.String("query-string"), QueryStringConfig: &types.QueryStringConditionConfig{
				Values: []types.QueryStringKeyValuePair{
					{Key: aws.String("version"), Value: aws.String("2")},
					{Value: aws.String("true")},
				},
			}},
		},
		{
			{Field: aws.String("host-header"), HostHeaderConfig: &types.HostHeaderConditionConfig{
				RegexValues: []string{"^api[0-9]+\\.example\\.com$"},
			}},
			{Field: aws.String("path-pattern"), Values: []string{"/legacy"}},
		},
		{
			{Field: aws.String("http-request-method"), HttpRequestMethodConfig: &types.HttpRequestMethodConditionConfig{
				Values: []string{"PUT"},
			}},
			{Field: aws.String("source-ip"), SourceIpConfig: &types.SourceIpConditionConfig{
				Values: []string{"10.0.0.0/8"},
			}},
		},
	}

	for i, conditions := range rules {
		_, err := client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
			ListenerArn: listener.Listeners[0].ListenerArn, Priority: aws.Int32(int32(i + 1)),
			Conditions: conditions, Actions: forward,
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	out, err := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{
		ListenerArn: listener.Listeners[0].ListenerArn,
	})
	if err != nil {
		t.Fatal(err)
	}

	conditions := map[string]any{}
	for _, rule := range out.Rules {
		conditions[aws.ToString(rule.Priority)] = elbv2Reported(t, rule.Conditions)
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), conditions)
}

// elbv2TLSSettings is what a listener reports of how it terminates TLS.
func elbv2TLSSettings(t *testing.T, client *elasticloadbalancingv2.Client, listener *string) any {
	t.Helper()

	out, err := client.DescribeListeners(t.Context(), &elasticloadbalancingv2.DescribeListenersInput{
		ListenerArns: []string{aws.ToString(listener)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := out.Listeners[0]

	return elbv2Reported(t, map[string]any{
		"protocol":     got.Protocol,
		"certificates": got.Certificates,
		"sslPolicy":    got.SslPolicy,
		"alpnPolicy":   got.AlpnPolicy,
		"mutual":       got.MutualAuthentication,
	})
}

// A listener keeps its certificate and TLS settings until its protocol no
// longer uses them.
func TestELBv2_ListenerTLS(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "tls")
	certificate := func(name string) []types.Certificate {
		return []types.Certificate{{CertificateArn: aws.String("arn:aws:acm:us-east-1:000000000000:certificate/" + name)}}
	}

	created, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, Port: aws.Int32(443), Protocol: types.ProtocolEnumHttps,
		Certificates:   certificate("first"),
		DefaultActions: []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}},
	})
	if err != nil {
		t.Fatal(err)
	}

	listener := created.Listeners[0].ListenerArn
	got := map[string]any{"1 created": elbv2TLSSettings(t, client, listener)}

	modify := func(step string, input *elasticloadbalancingv2.ModifyListenerInput) {
		input.ListenerArn = listener
		if _, err := client.ModifyListener(ctx, input); err != nil {
			t.Fatal(err)
		}

		got[step] = elbv2TLSSettings(t, client, listener)
	}

	modify("2 settings", &elasticloadbalancingv2.ModifyListenerInput{
		Certificates: certificate("second"),
		SslPolicy:    aws.String("ELBSecurityPolicy-TLS13-1-2-2021-06"),
		MutualAuthentication: &types.MutualAuthenticationAttributes{
			Mode: aws.String("verify"), IgnoreClientCertificateExpiry: aws.Bool(true),
			TrustStoreArn: aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:truststore/clients/0123456789abcdef"),
		},
	})
	modify("3 port only", &elasticloadbalancingv2.ModifyListenerInput{Port: aws.Int32(8443)})
	modify("4 plain HTTP", &elasticloadbalancingv2.ModifyListenerInput{Protocol: types.ProtocolEnumHttp})
	modify("5 TLS", &elasticloadbalancingv2.ModifyListenerInput{
		Protocol: types.ProtocolEnumTls, Certificates: certificate("third"), AlpnPolicy: []string{"HTTP2Preferred"},
	})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// elbv2Outcome is the error code of a call, and "ok" when it succeeded.
func elbv2Outcome(t *testing.T, err error) string {
	t.Helper()

	if err == nil {
		return "ok"
	}

	return elbv2CodeOf(t, err)
}

// Deletion protection holds a load balancer until it is turned off, and
// deleting what is already gone succeeds.
func TestELBv2_Deletion(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "protected")
	protect := func(value string) {
		if _, err := client.ModifyLoadBalancerAttributes(ctx, &elasticloadbalancingv2.ModifyLoadBalancerAttributesInput{
			LoadBalancerArn: lb,
			Attributes: []types.LoadBalancerAttribute{
				{Key: aws.String("deletion_protection.enabled"), Value: aws.String(value)},
			},
		}); err != nil {
			t.Fatal(err)
		}
	}
	deleteBalancer := func() string {
		_, err := client.DeleteLoadBalancer(ctx, &elasticloadbalancingv2.DeleteLoadBalancerInput{LoadBalancerArn: lb})

		return elbv2Outcome(t, err)
	}
	deleteGroup := func() string {
		_, err := client.DeleteTargetGroup(ctx, &elasticloadbalancingv2.DeleteTargetGroupInput{TargetGroupArn: group})

		return elbv2Outcome(t, err)
	}

	protect("true")

	got := []string{"protected: " + deleteBalancer()}

	if _, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{aws.ToString(lb)},
	}); err != nil {
		t.Fatal(err)
	}

	protect("false")

	got = append(got,
		"unprotected: "+deleteBalancer(), "deleted again: "+deleteBalancer(),
		"group: "+deleteGroup(), "group again: "+deleteGroup(),
	)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A listener never has two rules of one priority, and its default rule is not
// changed as a rule.
func TestELBv2_RulePriorities(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "priorities")
	forward := []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}}

	created, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, Port: aws.Int32(80), Protocol: types.ProtocolEnumHttp, DefaultActions: forward,
	})
	if err != nil {
		t.Fatal(err)
	}

	listener := created.Listeners[0].ListenerArn
	paths := map[string]string{}
	ruleARN := map[string]*string{}
	got := map[string]any{}
	create := func(path string, priority int32) string {
		out, err := client.CreateRule(ctx, &elasticloadbalancingv2.CreateRuleInput{
			ListenerArn: listener, Priority: aws.Int32(priority), Actions: forward,
			Conditions: []types.RuleCondition{{Field: aws.String("path-pattern"), Values: []string{path}}},
		})
		if err == nil {
			ruleARN[path] = out.Rules[0].RuleArn
			paths[aws.ToString(out.Rules[0].RuleArn)] = path
		}

		return elbv2Outcome(t, err)
	}
	order := func() []string {
		out, err := client.DescribeRules(ctx, &elasticloadbalancingv2.DescribeRulesInput{ListenerArn: listener})
		if err != nil {
			t.Fatal(err)
		}

		lines := make([]string, 0, len(out.Rules))
		for _, rule := range out.Rules {
			lines = append(lines, aws.ToString(rule.Priority)+" "+paths[aws.ToString(rule.RuleArn)])
		}

		return lines
	}
	prioritize := func(priorities ...types.RulePriorityPair) string {
		_, err := client.SetRulePriorities(ctx, &elasticloadbalancingv2.SetRulePrioritiesInput{RulePriorities: priorities})

		return elbv2Outcome(t, err)
	}
	pair := func(path string, priority int32) types.RulePriorityPair {
		return types.RulePriorityPair{RuleArn: ruleARN[path], Priority: aws.Int32(priority)}
	}

	got["1 create"] = []string{create("/a", 10), create("/b", 20), create("/c", 30)}
	got["2 priority in use"] = create("/d", 10)
	got["3 out of range"] = []string{create("/d", 0), create("/d", 50001), create("/d", 50000)}
	got["4 onto another rule"] = prioritize(pair("/a", 15), pair("/b", 30))
	got["5 order after the refusals"] = order()
	got["6 swap"] = prioritize(pair("/a", 20), pair("/b", 10))
	got["7 order after the swap"] = order()

	standard := aws.String(strings.Replace(aws.ToString(listener), ":listener/", ":listener-rule/", 1) + "/default")
	_, modifyErr := client.ModifyRule(ctx, &elasticloadbalancingv2.ModifyRuleInput{RuleArn: standard, Actions: forward})
	_, deleteErr := client.DeleteRule(ctx, &elasticloadbalancingv2.DeleteRuleInput{RuleArn: standard})
	got["8 default rule"] = []string{
		elbv2Outcome(t, modifyErr), elbv2Outcome(t, deleteErr),
		prioritize(types.RulePriorityPair{RuleArn: standard, Priority: aws.Int32(1)}),
	}

	if _, err := client.AddTags(ctx, &elasticloadbalancingv2.AddTagsInput{
		ResourceArns: []string{aws.ToString(standard)},
		Tags:         []types.Tag{{Key: aws.String("role"), Value: aws.String("fallback")}},
	}); err != nil {
		t.Fatal(err)
	}

	tags, err := client.DescribeTags(ctx, &elasticloadbalancingv2.DescribeTagsInput{
		ResourceArns: []string{aws.ToString(standard)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got["9 default rule tags"] = elbv2Reported(t, tags.TagDescriptions[0].Tags)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// Creating again with the same settings returns what exists; with others it is
// refused.
func TestELBv2_CreateAgain(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "again")
	forward := []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}}
	got := map[string]any{}

	again := func(step string, arn *string, err error, want *string) {
		outcome := elbv2Outcome(t, err)
		if err == nil {
			outcome = fmt.Sprintf("same resource=%t", aws.ToString(arn) == aws.ToString(want))
		}

		got[step] = outcome
	}

	balancer, err := client.CreateLoadBalancer(ctx, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("again"), Subnets: []string{"subnet-two", "subnet-one"},
	})
	if err != nil {
		t.Fatal(err)
	}

	again("1 load balancer", balancer.LoadBalancers[0].LoadBalancerArn, nil, lb)

	groups, err := client.CreateTargetGroup(ctx, elbv2HTTPGroup("again"))
	if err != nil {
		t.Fatal(err)
	}

	again("2 target group", groups.TargetGroups[0].TargetGroupArn, nil, group)

	listen := func(port int32, actions []types.Action) (*string, error) {
		out, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: lb, Port: aws.Int32(port), Protocol: types.ProtocolEnumHttp, DefaultActions: actions,
		})
		if err != nil {
			return nil, err
		}

		return out.Listeners[0].ListenerArn, nil
	}

	first, err := listen(80, forward)
	if err != nil {
		t.Fatal(err)
	}

	same, err := listen(80, forward)
	again("3 listener", same, err, first)

	other, err := listen(80, []types.Action{{
		Type:                types.ActionTypeEnumFixedResponse,
		FixedResponseConfig: &types.FixedResponseActionConfig{StatusCode: aws.String("404")},
	}})
	again("4 listener with another action", other, err, first)

	second, err := listen(81, forward)
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.ModifyListener(ctx, &elasticloadbalancingv2.ModifyListenerInput{
		ListenerArn: second, Port: aws.Int32(80),
	})
	got["5 modify onto a used port"] = elbv2Outcome(t, err)

	_, err = listen(82, []types.Action{})
	got["6 no default action"] = elbv2Outcome(t, err)

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A request that is refused for its name or its tags creates nothing.
func TestELBv2_RefusedCreate(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	tag := func(key string) types.Tag { return types.Tag{Key: aws.String(key), Value: aws.String("v")} }

	many := make([]types.Tag, 0, 51)
	for i := range 51 {
		many = append(many, tag(fmt.Sprintf("key-%d", i)))
	}

	got := map[string]any{}

	for name, in := range map[string]*elasticloadbalancingv2.CreateLoadBalancerInput{
		"too many tags": {Name: aws.String("refused-many"), Tags: many},
		"a tag twice":   {Name: aws.String("refused-twice"), Tags: []types.Tag{tag("a"), tag("a")}},
		"33 characters": {Name: aws.String("refused-" + strings.Repeat("x", 25))},
		"last hyphen":   {Name: aws.String("refused-")},
		"underscore":    {Name: aws.String("refused_name")},
		"internal-":     {Name: aws.String("internal-refused")},
	} {
		in.Subnets = []string{"subnet-one", "subnet-two"}
		_, createErr := client.CreateLoadBalancer(ctx, in)
		_, describeErr := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
			Names: []string{aws.ToString(in.Name)},
		})
		got[name] = elbv2Outcome(t, createErr) + ", then " + elbv2Outcome(t, describeErr)
	}

	group := elbv2HTTPGroup("refused-group")
	group.Tags = many
	_, createErr := client.CreateTargetGroup(ctx, group)
	_, describeErr := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		Names: []string{"refused-group"},
	})
	got["target group, too many tags"] = elbv2Outcome(t, createErr) + ", then " + elbv2Outcome(t, describeErr)

	golden.New(t).Assert(t.Name(), got)
}

// A listener has the attributes of its kind, and keeps those that are set.
func TestELBv2_ListenerAttributes(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "listener-attributes")
	network := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("listener-attributes-net"), Type: types.LoadBalancerTypeEnumNetwork,
		Subnets: []string{"subnet-one"},
	})
	tcp := elbv2HTTPGroup("listener-attributes-tcp")
	tcp.Protocol = types.ProtocolEnumTcp
	listen := func(lb, group *string, protocol types.ProtocolEnum) *string {
		out, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: lb, Port: aws.Int32(80), Protocol: protocol,
			DefaultActions: []types.Action{{Type: types.ActionTypeEnumForward, TargetGroupArn: group}},
		})
		if err != nil {
			t.Fatal(err)
		}

		return out.Listeners[0].ListenerArn
	}
	web := listen(lb, group, types.ProtocolEnumHttp)
	plain := listen(network, createELBv2TargetGroup(t, client, tcp), types.ProtocolEnumTcp)
	lines := func(attributes []types.ListenerAttribute) []string {
		out := make([]string, 0, len(attributes))
		for _, attribute := range attributes {
			out = append(out, aws.ToString(attribute.Key)+"="+aws.ToString(attribute.Value))
		}

		return out
	}
	describe := func(listener *string) []string {
		out, err := client.DescribeListenerAttributes(ctx, &elasticloadbalancingv2.DescribeListenerAttributesInput{
			ListenerArn: listener,
		})
		if err != nil {
			t.Fatal(err)
		}

		return lines(out.Attributes)
	}

	got := map[string]any{"1 application": describe(web), "2 network TCP": describe(plain)}

	modified, err := client.ModifyListenerAttributes(ctx, &elasticloadbalancingv2.ModifyListenerAttributesInput{
		ListenerArn: plain,
		Attributes: []types.ListenerAttribute{
			{Key: aws.String("tcp.idle_timeout.seconds"), Value: aws.String("60")},
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	got["3 modified"] = lines(modified.Attributes)
	got["4 read back"] = describe(plain)

	unknown := aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:listener/app/elb-missing/0/0")
	_, listenerErr := client.DescribeListenerAttributes(ctx, &elasticloadbalancingv2.DescribeListenerAttributesInput{
		ListenerArn: unknown,
	})
	_, capacityErr := client.DescribeCapacityReservation(ctx, &elasticloadbalancingv2.DescribeCapacityReservationInput{
		LoadBalancerArn: aws.String("arn:aws:elasticloadbalancing:us-east-1:000000000000:loadbalancer/app/elb-missing/0"),
	})
	got["5 unknown"] = []string{elbv2Outcome(t, listenerErr), elbv2Outcome(t, capacityErr)}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A weight outside 0 to 999 is refused.
func TestELBv2_Weights(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb, group := elbv2Listener(t, client, "weights")
	got := map[string]string{}

	for i, weight := range []int32{-1, 0, 999, 1000} {
		_, err := client.CreateListener(ctx, &elasticloadbalancingv2.CreateListenerInput{
			LoadBalancerArn: lb, Port: aws.Int32(int32(80 + i)), Protocol: types.ProtocolEnumHttp,
			DefaultActions: []types.Action{{
				Type: types.ActionTypeEnumForward,
				ForwardConfig: &types.ForwardActionConfig{TargetGroups: []types.TargetGroupTuple{
					{TargetGroupArn: group, Weight: aws.Int32(weight)},
				}},
			}},
		})
		got[fmt.Sprintf("weight %d", weight)] = elbv2Outcome(t, err)
	}

	golden.New(t).Assert(t.Name(), got)
}

// The subnet mappings of a load balancer and the protocol version and address
// type of a target group read back.
func TestELBv2_MappingsAndVersions(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("mapped"), Type: types.LoadBalancerTypeEnumNetwork,
		SubnetMappings: []types.SubnetMapping{
			{SubnetId: aws.String("subnet-one"), AllocationId: aws.String("eipalloc-one")},
			{SubnetId: aws.String("subnet-two"), PrivateIPv4Address: aws.String("10.0.2.10")},
		},
	})

	balancers, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{aws.ToString(lb)},
	})
	if err != nil {
		t.Fatal(err)
	}

	got := map[string]any{"zones": elbv2Reported(t, balancers.LoadBalancers[0].AvailabilityZones)}

	grpc := elbv2HTTPGroup("versions-grpc")
	grpc.ProtocolVersion = aws.String("GRPC")
	grpc.IpAddressType = types.TargetGroupIpAddressTypeEnumIpv6
	chosen := elbv2HTTPGroup("versions-code")
	chosen.ProtocolVersion = aws.String("GRPC")
	chosen.Matcher = &types.Matcher{GrpcCode: aws.String("0-99")}

	for _, input := range []*elasticloadbalancingv2.CreateTargetGroupInput{elbv2HTTPGroup("versions-plain"), grpc, chosen} {
		out, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{aws.ToString(createELBv2TargetGroup(t, client, input))},
		})
		if err != nil {
			t.Fatal(err)
		}

		group := out.TargetGroups[0]
		got[aws.ToString(group.TargetGroupName)] = elbv2Reported(t, map[string]any{
			"protocolVersion": group.ProtocolVersion, "ipAddressType": group.IpAddressType,
			"healthCheckPath": group.HealthCheckPath, "matcher": group.Matcher,
		})
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), got)
}

// A target group gets the health check and attributes of its kind.
func TestELBv2_TargetGroupDefaults(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	group := func(name string, protocol types.ProtocolEnum, targetType types.TargetTypeEnum) *elasticloadbalancingv2.CreateTargetGroupInput {
		input := &elasticloadbalancingv2.CreateTargetGroupInput{
			Name: aws.String("kind-" + name), Protocol: protocol, TargetType: targetType,
		}
		if targetType != types.TargetTypeEnumLambda {
			input.VpcId, input.Port = aws.String("vpc-12345678"), aws.Int32(80)
		}

		return input
	}
	got := map[string]any{}

	for name, input := range map[string]*elasticloadbalancingv2.CreateTargetGroupInput{
		"https":  group("https", types.ProtocolEnumHttps, types.TargetTypeEnumInstance),
		"tcp":    group("tcp", types.ProtocolEnumTcp, types.TargetTypeEnumInstance),
		"tcp-ip": group("tcp-ip", types.ProtocolEnumTcp, types.TargetTypeEnumIp),
		"udp":    group("udp", types.ProtocolEnumUdp, types.TargetTypeEnumInstance),
		// Network Load Balancer groups that are checked over HTTP and HTTPS.
		"tcp-http":  group("tcp-http", types.ProtocolEnumTcp, types.TargetTypeEnumInstance),
		"tls-https": group("tls-https", types.ProtocolEnumTls, types.TargetTypeEnumInstance),
		"geneve":    group("geneve", types.ProtocolEnumGeneve, types.TargetTypeEnumInstance),
		"lambda":    group("lambda", "", types.TargetTypeEnumLambda),
		"http2":     group("http2", types.ProtocolEnumHttp, types.TargetTypeEnumInstance),
	} {
		switch name {
		case "http2":
			input.ProtocolVersion = aws.String("HTTP2")
		case "tcp-http":
			input.HealthCheckProtocol = types.ProtocolEnumHttp
		case "tls-https":
			input.HealthCheckProtocol = types.ProtocolEnumHttps
		}

		arn := createELBv2TargetGroup(t, client, input)

		groups, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{aws.ToString(arn)},
		})
		if err != nil {
			t.Fatal(err)
		}

		attributes, err := client.DescribeTargetGroupAttributes(ctx, &elasticloadbalancingv2.DescribeTargetGroupAttributesInput{
			TargetGroupArn: arn,
		})
		if err != nil {
			t.Fatal(err)
		}

		described := groups.TargetGroups[0]
		got[name] = elbv2Reported(t, map[string]any{
			"healthCheck": []any{
				described.HealthCheckProtocol, described.HealthCheckPort, described.HealthCheckPath,
				described.HealthCheckIntervalSeconds, described.HealthCheckTimeoutSeconds,
				described.HealthyThresholdCount, described.UnhealthyThresholdCount, described.Matcher,
			},
			"attributes": attributes.Attributes,
		})
	}

	golden.New(t).Assert(t.Name(), got)
}

// A load balancer gets the attributes of its type and scheme, and setting one
// leaves the others at their defaults.
func TestELBv2_LoadBalancerDefaults(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	got := map[string]any{}

	for name, input := range map[string]*elasticloadbalancingv2.CreateLoadBalancerInput{
		"application": {Type: types.LoadBalancerTypeEnumApplication},
		"network":     {Type: types.LoadBalancerTypeEnumNetwork, Scheme: types.LoadBalancerSchemeEnumInternal},
		"gateway":     {Type: types.LoadBalancerTypeEnumGateway},
	} {
		input.Name, input.Subnets = aws.String("defaults-"+name), []string{"subnet-one", "subnet-two"}
		arn := createELBv2LoadBalancer(t, client, input)

		modified, err := client.ModifyLoadBalancerAttributes(ctx, &elasticloadbalancingv2.ModifyLoadBalancerAttributesInput{
			LoadBalancerArn: arn,
			Attributes: []types.LoadBalancerAttribute{
				{Key: aws.String("load_balancing.cross_zone.enabled"), Value: aws.String("true")},
			},
		})
		if err != nil {
			t.Fatal(err)
		}

		got[name] = elbv2Reported(t, modified.Attributes)
	}

	golden.New(t).Assert(t.Name(), got)
}

// A load balancer lives in the VPC and the zones of its subnets, and a subnet
// that EC2 does not hold is still accepted.
func TestELBv2_SubnetPlacement(t *testing.T) {
	client := newELBv2Client(t)
	network := newEC2Client(t)
	ctx := t.Context()

	vpc, err := network.CreateVpc(ctx, &ec2.CreateVpcInput{CidrBlock: aws.String("10.61.0.0/16")})
	if err != nil {
		t.Fatal(err)
	}

	subnets := []string{"subnet-unknown"}

	for _, subnet := range [][2]string{{"10.61.1.0/24", "us-east-1d"}, {"10.61.2.0/24", "us-east-1f"}} {
		created, err := network.CreateSubnet(ctx, &ec2.CreateSubnetInput{
			VpcId: vpc.Vpc.VpcId, CidrBlock: aws.String(subnet[0]), AvailabilityZone: aws.String(subnet[1]),
		})
		if err != nil {
			t.Fatal(err)
		}

		subnets = append(subnets, aws.ToString(created.Subnet.SubnetId))
	}

	arn := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("placed"), Subnets: subnets,
	})

	out, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{aws.ToString(arn)},
	})
	if err != nil {
		t.Fatal(err)
	}

	zones := map[string]string{}
	for _, zone := range out.LoadBalancers[0].AvailabilityZones {
		zones[aws.ToString(zone.SubnetId)] = aws.ToString(zone.ZoneName)
	}

	golden.New(t).Assert(t.Name(), map[string]any{
		"in the VPC of the subnets": aws.ToString(out.LoadBalancers[0].VpcId) == aws.ToString(vpc.Vpc.VpcId),
		"zones":                     []string{zones[subnets[0]], zones[subnets[1]], zones[subnets[2]]},
	})
}

// A Gateway Load Balancer and its listener say gwy in their ARNs.
func TestELBv2_GatewayARNs(t *testing.T) {
	client := newELBv2Client(t)
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("appliance"), Type: types.LoadBalancerTypeEnumGateway, Subnets: []string{"subnet-one"},
	})
	group := createELBv2TargetGroup(t, client, &elasticloadbalancingv2.CreateTargetGroupInput{
		Name: aws.String("appliance"), Protocol: types.ProtocolEnumGeneve, Port: aws.Int32(6081), VpcId: aws.String("vpc-12345678"),
	})

	listener, err := client.CreateListener(t.Context(), &elasticloadbalancingv2.CreateListenerInput{
		LoadBalancerArn: lb, DefaultActions: elbv2Forward(group),
	})
	if err != nil {
		t.Fatal(err)
	}

	// The resource part of an ARN without its IDs.
	kind := func(arn string) string {
		parts := strings.Split(arn[strings.LastIndex(arn, ":")+1:], "/")

		return strings.Join(parts[:3], "/")
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), []string{
		kind(aws.ToString(lb)), kind(aws.ToString(listener.Listeners[0].ListenerArn)),
	})
}

// ModifyTargetGroup changes the settings it is given and keeps the rest, and
// the path and success codes go with the health check protocol.
func TestELBv2_ModifyTargetGroup(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()
	arn := createELBv2TargetGroup(t, client, elbv2HTTPGroup("changed"))
	got := []any{}

	for _, input := range []*elasticloadbalancingv2.ModifyTargetGroupInput{
		{HealthCheckPath: aws.String("/ready"), Matcher: &types.Matcher{HttpCode: aws.String("200-204")}},
		{HealthCheckIntervalSeconds: aws.Int32(17), HealthCheckTimeoutSeconds: aws.Int32(7), HealthyThresholdCount: aws.Int32(3)},
		{HealthCheckProtocol: types.ProtocolEnumTcp, HealthCheckPort: aws.String("81")},
		{HealthCheckProtocol: types.ProtocolEnumHttps, UnhealthyThresholdCount: aws.Int32(4)},
	} {
		input.TargetGroupArn = arn

		if _, err := client.ModifyTargetGroup(ctx, input); err != nil {
			t.Fatal(err)
		}

		out, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
			TargetGroupArns: []string{aws.ToString(arn)},
		})
		if err != nil {
			t.Fatal(err)
		}

		group := out.TargetGroups[0]
		got = append(got, elbv2Reported(t, []any{
			group.HealthCheckProtocol, group.HealthCheckPort, group.HealthCheckPath,
			group.HealthCheckIntervalSeconds, group.HealthCheckTimeoutSeconds,
			group.HealthyThresholdCount, group.UnhealthyThresholdCount, group.Matcher,
		}))
	}

	_, err := client.ModifyTargetGroup(ctx, &elasticloadbalancingv2.ModifyTargetGroupInput{
		TargetGroupArn: aws.String(aws.ToString(arn) + "0"),
	})

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), append(got, elbv2CodeOf(t, err)))
}

// String members that look like numbers or booleans stay strings.
func TestELBv2_StringsThatLookLikeNumbers(t *testing.T) {
	client := newELBv2Client(t)
	ctx := t.Context()

	probed := elbv2HTTPGroup("12345")
	probed.HealthCheckPort = aws.String("8081")
	first := createELBv2TargetGroup(t, client, probed)
	second := createELBv2TargetGroup(t, client, elbv2HTTPGroup("true"))
	lb := createELBv2LoadBalancer(t, client, &elasticloadbalancingv2.CreateLoadBalancerInput{
		Name: aws.String("54321"), Subnets: []string{"subnet-one", "subnet-two"},
	})

	groups, err := client.DescribeTargetGroups(ctx, &elasticloadbalancingv2.DescribeTargetGroupsInput{
		TargetGroupArns: []string{aws.ToString(first), aws.ToString(second)},
	})
	if err != nil {
		t.Fatal(err)
	}

	balancers, err := client.DescribeLoadBalancers(ctx, &elasticloadbalancingv2.DescribeLoadBalancersInput{
		LoadBalancerArns: []string{aws.ToString(lb)},
	})
	if err != nil {
		t.Fatal(err)
	}

	lines := []string{"load balancer " + aws.ToString(balancers.LoadBalancers[0].LoadBalancerName)}
	for _, group := range groups.TargetGroups {
		lines = append(lines, fmt.Sprintf("target group %s health check port %s",
			aws.ToString(group.TargetGroupName), aws.ToString(group.HealthCheckPort)))
	}

	golden.New(t, golden.WithIgnoreOrder(false)).Assert(t.Name(), lines)
}
