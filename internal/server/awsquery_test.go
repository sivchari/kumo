package server

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
)

const (
	querySNS           = "sns"
	actionDescribeTags = "DescribeTags"
)

func TestParseServiceFromUserAgent(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		userAgent string
		want      string
	}{
		{
			name:      "standard AWS SDK Go v2 with rds",
			userAgent: "aws-sdk-go-v2/1.36.3 ua/2.1 api/rds#1.5.0 os/linux lang/go#1.25.0",
			want:      queryRDS,
		},
		{
			name:      queryNeptune,
			userAgent: "aws-sdk-go-v2/1.36.3 ua/2.1 api/neptune#1.48.11 os/linux lang/go#1.25.0",
			want:      queryNeptune,
		},
		{
			name:      queryDocumentDB,
			userAgent: "aws-sdk-go-v2/1.36.3 api/docdb#1.48.11",
			want:      queryDocumentDB,
		},
		{
			name:      "no api token",
			userAgent: "aws-sdk-go-v2/1.36.3 ua/2.1",
			want:      "",
		},
		{
			name:      "empty string",
			userAgent: "",
			want:      "",
		},
		{
			name:      "Java sdk sns upper case",
			userAgent: "aws-sdk-java/2.44.12 md/io#sync md/http#Apache ua/2.1 api/SNS#2.44.x os/Linux#6.1 lang/java#17 md/OpenJDK_64-Bit_Server_VM#17 md/vendor#OpenJDK md/en_US",
			want:      querySNS,
		},
		{
			name:      "JavaScript sdk auto scaling",
			userAgent: "aws-sdk-js/3.0.0 ua/2.1 os/linux lang/js md/nodejs#22.0.0 api/auto-scaling#3.0.0",
			want:      queryAutoScaling,
		},
		{
			name:      "Java sdk auto scaling",
			userAgent: "aws-sdk-java/2.44.12 ua/2.1 api/Auto_Scaling#2.44.x os/Linux#6.1 lang/java#17",
			want:      queryAutoScaling,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := parseServiceFromUserAgent(tt.userAgent)
			if got != tt.want {
				t.Errorf("parseServiceFromUserAgent(%q) = %q, want %q", tt.userAgent, got, tt.want)
			}
		})
	}
}

// The User-Agents of the SDKs for the services whose ID has several words.
func TestParseServiceFromUserAgent_SeveralWordServiceID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, api, want string
	}{
		{name: ".NET auto scaling", api: "api/Auto Scaling#4.1.100.1", want: queryAutoScaling},
		{name: "C++ auto scaling", api: "api/Auto Scaling", want: queryAutoScaling},
		{name: "Go elbv2", api: "api/elasticloadbalancingv2#1.54.7", want: queryELBv2},
		{name: "JavaScript elbv2", api: "api/elastic-load-balancing-v2#3.0.0", want: queryELBv2},
		{name: "Java elbv2", api: "api/Elastic_Load_Balancing_v2#2.44.x", want: queryELBv2},
		{name: ".NET elbv2", api: "api/Elastic Load Balancing v2#4.1.100.1", want: queryELBv2},
		{name: "C++ elbv2", api: "api/Elastic Load Balancing v2", want: queryELBv2},
		{name: "Go beanstalk", api: "api/elasticbeanstalk#1.34.0", want: queryElasticBeanstalk},
		{name: "JavaScript beanstalk", api: "api/elastic-beanstalk#3.0.0", want: queryElasticBeanstalk},
		{name: "Java beanstalk", api: "api/Elastic_Beanstalk#2.44.x", want: queryElasticBeanstalk},
		{name: ".NET beanstalk", api: "api/Elastic Beanstalk#4.1.100.1", want: queryElasticBeanstalk},
		// kumo has no Classic Load Balancing, whose name begins like that of v2.
		{name: ".NET classic load balancing", api: "api/Elastic Load Balancing#4.1.100.1", want: "elastic"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			userAgent := "aws-sdk/1.0.0 ua/2.1 " + tt.api + " os/linux"
			if got := parseServiceFromUserAgent(userAgent); got != tt.want {
				t.Errorf("parseServiceFromUserAgent(%q) = %q, want %q", userAgent, got, tt.want)
			}
		})
	}
}

func TestQueryDispatcher_RoutesViaUserAgent(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()

	called := false

	d.RegisterAction("DescribeInstances", "EC2", queryEC2, func(w http.ResponseWriter, _ *http.Request) {
		called = true

		w.WriteHeader(http.StatusOK)
	})

	body := strings.NewReader("Action=DescribeInstances&Version=2016-11-15")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "aws-sdk-go-v2/1.36.3 api/ec2#1.0.0 os/linux")

	rec := httptest.NewRecorder()

	d.ServeHTTP(rec, req)

	if !called {
		t.Error("expected handler to be called")
	}

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
}

func TestQueryDispatcher_MarksRequestAsQueryProtocol(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()

	marked := false

	d.RegisterAction("DescribeAlarms", "GraniteServiceVersion20100801", queryCloudWatch, func(w http.ResponseWriter, r *http.Request) {
		marked = service.IsQueryProtocol(r)

		w.WriteHeader(http.StatusOK)
	})

	body := strings.NewReader("Action=DescribeAlarms&Version=2010-08-01")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "aws-sdk-go-v2/1.36.3 api/cloudwatch#1.0.0 os/linux")

	d.ServeHTTP(httptest.NewRecorder(), req)

	if !marked {
		t.Error("expected the handler to see the request marked as Query protocol")
	}

	if service.IsQueryProtocol(req) {
		t.Error("expected the caller's request to stay unmarked")
	}
}

func TestQueryDispatcher_DisambiguatesOverlappingActions(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()

	rdsHandler := false
	neptuneHandler := false

	d.RegisterAction("CreateDBCluster", "AmazonRDSv19", queryRDS, func(w http.ResponseWriter, _ *http.Request) {
		rdsHandler = true

		w.WriteHeader(http.StatusOK)
	})
	d.RegisterAction("CreateDBCluster", "AmazonNeptuneDataService", queryNeptune, func(w http.ResponseWriter, _ *http.Request) {
		neptuneHandler = true

		w.WriteHeader(http.StatusOK)
	})

	body := strings.NewReader("Action=CreateDBCluster&Version=2014-10-31")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "aws-sdk-go-v2/1.36.3 api/neptune#1.48.11 os/linux")

	rec := httptest.NewRecorder()

	d.ServeHTTP(rec, req)

	if rdsHandler {
		t.Error("RDS handler should not have been called")
	}

	if !neptuneHandler {
		t.Error("Neptune handler should have been called")
	}

	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}
}

func TestQueryDispatcher_MissingUserAgent_UniqueAction(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()

	called := false

	d.RegisterAction("CreateDBCluster", "AmazonRDSv19", queryRDS, func(w http.ResponseWriter, _ *http.Request) {
		called = true

		w.WriteHeader(http.StatusOK)
	})

	body := strings.NewReader("Action=CreateDBCluster&Version=2014-10-31")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rec := httptest.NewRecorder()

	d.ServeHTTP(rec, req)

	// When the action is unique across all services, the dispatcher should
	// fall back to action-based lookup even without a User-Agent header.
	if rec.Code != http.StatusOK {
		t.Errorf("expected status 200, got %d", rec.Code)
	}

	if !called {
		t.Error("expected handler to be called via fallback")
	}
}

func TestQueryDispatcher_MissingUserAgent_AmbiguousAction(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()

	d.RegisterAction("CreateDBCluster", "AmazonRDSv19", queryRDS, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	d.RegisterAction("CreateDBCluster", "AmazonNeptuneDataService", queryNeptune, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	body := strings.NewReader("Action=CreateDBCluster&Version=2014-10-31")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	rec := httptest.NewRecorder()

	d.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", rec.Code)
	}

	if !strings.Contains(rec.Body.String(), "AmbiguousAction") {
		t.Errorf("expected AmbiguousAction error, got %s", rec.Body.String())
	}
}

// The signing name settles an ambiguous action when the User-Agent names no
// service.
func TestQueryDispatcher_MissingUserAgent_SigningName(t *testing.T) {
	t.Parallel()

	const first, second = "first-service", "second-service"

	tests := []struct {
		name, signingName, want string
		status                  int
	}{
		{name: "first service", signingName: first, want: first, status: http.StatusOK},
		{name: "second service", signingName: second, want: second, status: http.StatusOK},
		{name: "a service without the action", signingName: "sqs", status: http.StatusBadRequest},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := NewQueryProtocolDispatcher()
			called := ""

			for _, id := range []string{first, second} {
				d.RegisterAction(actionDescribeTags, id, id, func(http.ResponseWriter, *http.Request) {
					called = id
				})
			}

			body := strings.NewReader("Action=DescribeTags&Version=2011-01-01")
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("Authorization",
				"AWS4-HMAC-SHA256 Credential=test/20300101/us-east-1/"+tt.signingName+"/aws4_request")

			rec := httptest.NewRecorder()
			d.ServeHTTP(rec, req)

			if rec.Code != tt.status || called != tt.want {
				t.Errorf("status %d, handler %q; want %d, %q", rec.Code, called, tt.status, tt.want)
			}
		})
	}
}

// Requests that say nothing, or not enough, about the service they mean.
func TestQueryDispatcher_MissingUserAgent_SharedActions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, action, signingName string
		owners                    []string
		want                      string
	}{
		{name: "unsigned DeletePolicy stays with IAM", action: "DeletePolicy", owners: []string{queryAutoScaling, queryIAM}, want: queryIAM},
		{name: "unsigned DeleteTags stays with EC2", action: "DeleteTags", owners: []string{queryAutoScaling, queryEC2}, want: queryEC2},
		{name: "signed DeleteTags", action: "DeleteTags", signingName: queryAutoScaling, owners: []string{queryAutoScaling, queryEC2}, want: queryAutoScaling},
		{name: "unsigned DescribeTags", action: actionDescribeTags, owners: []string{queryAutoScaling, queryEC2}},
		{name: "signed as rds", action: "CreateDBCluster", signingName: queryRDS, owners: []string{queryDocumentDB, queryNeptune, queryRDS}},
		{name: "signed as rds, one owner", action: "CreateDBProxy", signingName: queryRDS, owners: []string{queryRDS}, want: queryRDS},
		{name: "signed as rds, only RDS among its signers", action: "ListTagsForResource", signingName: queryRDS, owners: []string{queryCloudWatch, queryRDS, querySNS}, want: queryRDS},
		{name: "signed as rds, only Neptune among its signers", action: "DescribeEvents", signingName: queryRDS, owners: []string{queryElasticBeanstalk, queryNeptune}, want: queryNeptune},
		{name: "signed as rds, two signers and another", action: "ModifyDBCluster", signingName: queryRDS, owners: []string{queryDocumentDB, queryEC2, queryRDS}},
		{name: "signed as rds, no signer", action: actionDescribeTags, signingName: queryRDS, owners: []string{queryAutoScaling, queryEC2}},
		{name: "ELBv2 signs as elasticloadbalancing", action: actionDescribeTags, signingName: "elasticloadbalancing", owners: []string{queryAutoScaling, queryEC2, queryELBv2}, want: queryELBv2},
		{name: "CloudWatch signs as monitoring", action: "TagResource", signingName: "monitoring", owners: []string{queryCloudWatch, querySNS}, want: queryCloudWatch},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			d := NewQueryProtocolDispatcher()
			called := ""

			for _, id := range tt.owners {
				d.RegisterAction(tt.action, id, id, func(http.ResponseWriter, *http.Request) {
					called = id
				})
			}

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader("Action="+tt.action))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")

			if tt.signingName != "" {
				req.Header.Set("Authorization",
					"AWS4-HMAC-SHA256 Credential=test/20300101/us-east-1/"+tt.signingName+"/aws4_request")
			}

			rec := httptest.NewRecorder()
			d.ServeHTTP(rec, req)

			if called != tt.want {
				t.Errorf("handler %q, want %q", called, tt.want)
			}

			if tt.want == "" && !strings.Contains(rec.Body.String(), "AmbiguousAction") {
				t.Errorf("expected AmbiguousAction, got %s", rec.Body.String())
			}
		})
	}
}

func TestQueryDispatcher_UnknownService(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()

	d.RegisterAction("CreateDBCluster", "AmazonRDSv19", queryRDS, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	body := strings.NewReader("Action=CreateDBCluster&Version=2014-10-31")
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", body)

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "aws-sdk-go-v2/1.36.3 api/unknown#1.0.0 os/linux")

	rec := httptest.NewRecorder()

	d.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("expected status 400, got %d", rec.Code)
	}

	if !strings.Contains(rec.Body.String(), "UnknownService") {
		t.Errorf("expected UnknownService error, got %s", rec.Body.String())
	}
}

const codeUnknownAction = "UnknownAction"

var dispatcherErrorTests = []struct {
	name      string
	userAgent string
	body      string
	wantEC2   bool
	wantCode  string
}{
	{
		name:      "EC2 unknown action",
		userAgent: "aws-sdk-go-v2/1.36.3 api/ec2#1.0.0 os/linux",
		body:      "Action=NonExistentAction&Version=2016-11-15",
		wantEC2:   true,
		wantCode:  codeUnknownAction,
	},
	{
		name:     "EC2 recognised by Version without a User-Agent",
		body:     "Action=NonExistentAction&Version=2016-11-15",
		wantEC2:  true,
		wantCode: codeUnknownAction,
	},
	{
		name:      "EC2 missing action",
		userAgent: "aws-sdk-go-v2/1.36.3 api/ec2#1.0.0 os/linux",
		body:      "Version=2016-11-15",
		wantEC2:   true,
		wantCode:  "MissingAction",
	},
	{
		name:      "STS unknown action",
		userAgent: "aws-sdk-go-v2/1.36.3 api/sts#1.0.0 os/linux",
		body:      "Action=NonExistentAction&Version=2011-06-15",
		wantCode:  codeUnknownAction,
	},
	{
		name:      "SNS unknown action",
		userAgent: "aws-sdk-go-v2/1.36.3 api/sns#1.0.0 os/linux",
		body:      "Action=NonExistentAction&Version=2010-03-31",
		wantCode:  codeUnknownAction,
	},
	{
		name:      "RDS unknown action",
		userAgent: "aws-sdk-go-v2/1.36.3 api/rds#1.0.0 os/linux",
		body:      "Action=NonExistentAction&Version=2014-10-31",
		wantCode:  codeUnknownAction,
	},
	{
		name:      "CloudWatch missing action",
		userAgent: "aws-cli/2.27.25 api/cloudwatch#2010-08-01",
		body:      "Version=2010-08-01",
		wantCode:  "MissingAction",
	},
	{
		name:      "unknown service",
		userAgent: "aws-sdk-go-v2/1.36.3 api/nosuchservice#1.0.0 os/linux",
		body:      "Action=DescribeInstances&Version=2010-03-31",
		wantCode:  "UnknownService",
	},
}

func TestQueryDispatcher_ErrorsAreXMLInTheServiceShape(t *testing.T) {
	t.Parallel()

	d := NewQueryProtocolDispatcher()
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }

	d.RegisterAction("DescribeInstances", "EC2", queryEC2, ok)
	d.RegisterAction("GetCallerIdentity", "AWSSecurityTokenServiceV20110615", "sts", ok)
	d.RegisterAction("CreateTopic", "AmazonSimpleNotificationService", querySNS, ok)
	d.RegisterAction("DescribeDBInstances", "AmazonRDSv19", queryRDS, ok)
	d.RegisterAction("DescribeAlarms", "GraniteServiceVersion20100801", queryCloudWatch, ok)

	for _, tt := range dispatcherErrorTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			req.Header.Set("User-Agent", tt.userAgent)

			rec := httptest.NewRecorder()
			d.ServeHTTP(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}

			if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/xml") {
				t.Errorf("Content-Type = %q, want text/xml", rec.Header().Get("Content-Type"))
			}

			gotCode, gotRoot := decodeDispatcherError(t, rec.Body.Bytes())

			wantRoot := "ErrorResponse"
			if tt.wantEC2 {
				wantRoot = "Response"
			}

			if gotRoot != wantRoot || gotCode != tt.wantCode {
				t.Errorf("got <%s> code %q, want <%s> code %q; body=%s", gotRoot, gotCode, wantRoot, tt.wantCode, rec.Body.String())
			}
		})
	}
}

func decodeDispatcherError(t *testing.T, body []byte) (code, root string) {
	t.Helper()

	var resp struct {
		XMLName   xml.Name
		Code      string `xml:"Error>Code"`
		EC2Code   string `xml:"Errors>Error>Code"`
		RequestID string `xml:"RequestId"`
		EC2ReqID  string `xml:"RequestID"`
	}

	if err := xml.Unmarshal(body, &resp); err != nil {
		t.Fatalf("error body is not XML: %v body=%s", err, body)
	}

	if resp.XMLName.Local == "Response" {
		if resp.EC2ReqID == "" {
			t.Errorf("EC2 error has no RequestID: %s", body)
		}

		return resp.EC2Code, resp.XMLName.Local
	}

	if resp.RequestID == "" {
		t.Errorf("error has no RequestId: %s", body)
	}

	return resp.Code, resp.XMLName.Local
}

const formValueKey = "Value"

// formToJSONTests covers the form-to-JSON conversions that
// QueryProtocolDispatcher relies on before dispatching to a JSON protocol
// handler.
var formToJSONTests = []struct {
	name string
	form url.Values
	want map[string]any
}{
	{
		name: "scalar member list",
		form: url.Values{
			"Subnets.member.1": {"subnet-1"},
			"Subnets.member.2": {"subnet-2"},
		},
		want: map[string]any{
			"Subnets": []any{"subnet-1", "subnet-2"},
		},
	},
	{
		name: "struct member list (SNS CreateTopic / RDS AddTagsToResource Tags)",
		form: url.Values{
			"Action":              {"CreateTopic"},
			"Tags.member.1.Key":   {"env"},
			"Tags.member.1.Value": {"terraform"},
			"Tags.member.2.Key":   {"team"},
			"Tags.member.2.Value": {"platform"},
		},
		want: map[string]any{
			"Tags": []any{
				map[string]any{"Key": "env", formValueKey: "terraform"},
				map[string]any{"Key": "team", formValueKey: "platform"},
			},
		},
	},
	{
		name: "nested structs and lists inside members (GetMetricData)",
		form: url.Values{
			"MetricDataQueries.member.1.Id":                                          {"m"},
			"MetricDataQueries.member.1.MetricStat.Metric.Namespace":                 {"Kumo/Test"},
			"MetricDataQueries.member.1.MetricStat.Metric.MetricName":                {"Latency"},
			"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.1.Name":  {"Account"},
			"MetricDataQueries.member.1.MetricStat.Metric.Dimensions.member.1.Value": {"123"},
			"MetricDataQueries.member.1.MetricStat.Period":                           {"60"},
			"MetricDataQueries.member.1.MetricStat.Stat":                             {"Sum"},
			"MetricDataQueries.member.2.Id":                                          {"e"},
			"MetricDataQueries.member.2.Expression":                                  {"m * 2"},
		},
		want: map[string]any{
			"MetricDataQueries": []any{
				map[string]any{
					"Id": "m",
					"MetricStat": map[string]any{
						"Metric": map[string]any{
							"Namespace":  "Kumo/Test",
							"MetricName": "Latency",
							"Dimensions": []any{map[string]any{"Name": "Account", formValueKey: float64(123)}},
						},
						"Period": float64(60),
						"Stat":   "Sum",
					},
				},
				map[string]any{"Id": "e", "Expression": "m * 2"},
			},
		},
	},
	{
		name: "scalar list inside a member (RDS DescribeDBInstances Filters)",
		form: url.Values{
			"Filters.member.1.Name":            {"engine"},
			"Filters.member.1.Values.member.1": {"postgres"},
			"Filters.member.1.Values.member.2": {"mysql"},
		},
		want: map[string]any{
			"Filters": []any{
				map[string]any{"Name": "engine", "Values": []any{"postgres", "mysql"}},
			},
		},
	},
	{
		name: "several struct lists side by side (CloudFormation CreateStack)",
		form: url.Values{
			"StackName":                          {"app"},
			"Parameters.member.1.ParameterKey":   {"Env"},
			"Parameters.member.1.ParameterValue": {"prod"},
			"Parameters.member.2.ParameterKey":   {"Size"},
			"Parameters.member.2.ParameterValue": {"3"},
			"Capabilities.member.1":              {"CAPABILITY_IAM"},
			"NotificationARNs.member.1":          {"arn:aws:sns:us-east-1:000000000000:t"},
		},
		want: map[string]any{
			"StackName": "app",
			"Parameters": []any{
				map[string]any{"ParameterKey": "Env", "ParameterValue": "prod"},
				map[string]any{"ParameterKey": "Size", "ParameterValue": float64(3)},
			},
			"Capabilities":     []any{"CAPABILITY_IAM"},
			"NotificationARNs": []any{"arn:aws:sns:us-east-1:000000000000:t"},
		},
	},
	{
		name: "struct and scalar lists nested in members (ELBv2 CreateRule)",
		form: url.Values{
			"Conditions.member.1.Field":                                           {"path-pattern"},
			"Conditions.member.1.Values.member.1":                                 {"/api/*"},
			"Actions.member.1.Type":                                               {"forward"},
			"Actions.member.1.ForwardConfig.TargetGroups.member.1.TargetGroupArn": {"arn:tg/a"},
			"Actions.member.1.ForwardConfig.TargetGroups.member.1.Weight":         {"80"},
			"Actions.member.1.ForwardConfig.TargetGroups.member.2.TargetGroupArn": {"arn:tg/b"},
			"Actions.member.1.ForwardConfig.TargetGroups.member.2.Weight":         {"20"},
		},
		want: map[string]any{
			"Conditions": []any{
				map[string]any{"Field": "path-pattern", "Values": []any{"/api/*"}},
			},
			"Actions": []any{
				map[string]any{
					"Type": "forward",
					"ForwardConfig": map[string]any{
						"TargetGroups": []any{
							map[string]any{"TargetGroupArn": "arn:tg/a", "Weight": float64(80)},
							map[string]any{"TargetGroupArn": "arn:tg/b", "Weight": float64(20)},
						},
					},
				},
			},
		},
	},
	{
		name: "dotted top-level fields stay flat (SES SendEmail)",
		form: url.Values{
			"Source":                           {"a@example.com"},
			"Destination.ToAddresses.member.1": {"b@example.com"},
			"Message.Subject.Data":             {"hi"},
			"Message.Body.Text.Data":           {"body"},
		},
		want: map[string]any{
			"Source":                  "a@example.com",
			"Destination.ToAddresses": []any{"b@example.com"},
			"Message.Subject.Data":    "hi",
			"Message.Body.Text.Data":  "body",
		},
	},
	{
		name: "only canonical numbers and booleans are converted",
		form: url.Values{
			"Count":    {"42"},
			"Offset":   {"-5"},
			"Disabled": {"false"},
			"OwnerId":  {"012345678901"},
			"Signed":   {"+5"},
			"Letter":   {"t"},
			"Upper":    {"TRUE"},
			"Zip":      {"0042"},
		},
		want: map[string]any{
			"Count":    float64(42),
			"Offset":   float64(-5),
			"Disabled": false,
			"OwnerId":  "012345678901",
			"Signed":   "+5",
			"Letter":   "t",
			"Upper":    "TRUE",
			"Zip":      "0042",
		},
	},
	{
		name: "Attributes.entry still works",
		form: url.Values{
			"Attributes.entry.1.key":   {"VisibilityTimeout"},
			"Attributes.entry.1.value": {"30"},
		},
		want: map[string]any{
			"Attributes": map[string]any{"VisibilityTimeout": "30"},
		},
	},
}

func TestFormToJSON(t *testing.T) {
	t.Parallel()

	for _, tt := range formToJSONTests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got := formToJSON(tt.form)

			var gotMap map[string]any
			if err := json.Unmarshal(got, &gotMap); err != nil {
				t.Fatalf("failed to unmarshal formToJSON output %s: %v", got, err)
			}

			if !reflect.DeepEqual(gotMap, tt.want) {
				t.Errorf("formToJSON(%v) = %v, want %v", tt.form, gotMap, tt.want)
			}
		})
	}
}

// TestFormToJSON_MessageAttributesKeepRawValues guards SNS/SQS message
// attribute values against the numeric/boolean coercion parseFormValue
// applies to ordinary form fields: "42" and "true" are opaque attribute
// values and BinaryValue must travel as its base64 text.
func TestFormToJSON_MessageAttributesKeepRawValues(t *testing.T) {
	t.Parallel()

	form := map[string][]string{
		"MessageAttributes.entry.1.Name":              {"count"},
		"MessageAttributes.entry.1.Value.DataType":    {"Number"},
		"MessageAttributes.entry.1.Value.StringValue": {"007"},
		"MessageAttributes.entry.2.Name":              {"flag"},
		"MessageAttributes.entry.2.Value.DataType":    {"String"},
		"MessageAttributes.entry.2.Value.StringValue": {"true"},
		"MessageAttributes.entry.3.Name":              {"blob"},
		"MessageAttributes.entry.3.Value.DataType":    {"Binary"},
		"MessageAttributes.entry.3.Value.BinaryValue": {"aGk="},
	}

	var got map[string]any
	if err := json.Unmarshal(formToJSON(form), &got); err != nil {
		t.Fatalf("failed to unmarshal formToJSON output: %v", err)
	}

	const dataTypeKey = "DataType"

	want := map[string]any{"MessageAttributes": map[string]any{
		"count": map[string]any{dataTypeKey: "Number", "StringValue": "007"},
		"flag":  map[string]any{dataTypeKey: "String", "StringValue": "true"},
		"blob":  map[string]any{dataTypeKey: "Binary", "BinaryValue": "aGk="},
	}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("formToJSON(message attributes) = %v, want %v", got, want)
	}
}

// TestFormToJSON_MemberMessageAttributes guards the message attributes of a
// list member (SNS PublishBatch): they fold into the same name-keyed map as a
// top-level request and keep their raw values.
func TestFormToJSON_MemberMessageAttributes(t *testing.T) {
	t.Parallel()

	const (
		entries  = "PublishBatchRequestEntries"
		prefix   = entries + ".member."
		attrsKey = "MessageAttributes"
		dataType = "DataType"
		strValue = "StringValue"
		numType  = "Number"
		strType  = "String"
	)

	form := map[string][]string{
		prefix + "1.Id":                                         {"1"},
		prefix + "1.Message":                                    {"42"},
		prefix + "1." + attrsKey + ".entry.1.Name":              {"qty"},
		prefix + "1." + attrsKey + ".entry.1.Value." + dataType: {numType},
		prefix + "1." + attrsKey + ".entry.1.Value." + strValue: {"007"},
		prefix + "2.Id":                                         {"2"},
		prefix + "2." + attrsKey + ".entry.1.Name":              {"label"},
		prefix + "2." + attrsKey + ".entry.1.Value." + dataType: {strType},
		prefix + "2." + attrsKey + ".entry.1.Value." + strValue: {"off"},
	}

	var got map[string]any
	if err := json.Unmarshal(formToJSON(form), &got); err != nil {
		t.Fatalf("failed to unmarshal formToJSON output: %v", err)
	}

	want := map[string]any{entries: []any{
		map[string]any{
			"Id":      float64(1),
			"Message": float64(42),
			attrsKey: map[string]any{
				"qty": map[string]any{dataType: numType, strValue: "007"},
			},
		},
		map[string]any{
			"Id": float64(2),
			attrsKey: map[string]any{
				"label": map[string]any{dataType: strType, strValue: "off"},
			},
		},
	}}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("formToJSON(member message attributes) = %v, want %v", got, want)
	}
}
