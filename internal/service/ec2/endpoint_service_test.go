package ec2

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// The zones of a service are those DescribeAvailabilityZones reports, where
// subnets can be, whatever region the request is signed for.
func TestDescribeVpcEndpointServices_Zones(t *testing.T) {
	t.Parallel()

	const signed = "eu-west-1"

	svc := New(NewMemoryStorage())
	svc.region = defaultRegion

	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	r.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential=test/20260101/"+signed+"/ec2/aws4_request")
	r.Form = url.Values{"ServiceName.1": {awsServicePrefix + signed + ".ssm"}}

	w := httptest.NewRecorder()
	svc.DescribeVpcEndpointServices(w, r)

	body := w.Body.String()

	for _, zone := range zonesInRegion(defaultRegion) {
		if !strings.Contains(body, ">"+zone.Name+"<") || !strings.Contains(body, ">"+zone.ID+"<") {
			t.Errorf("response lacks zone %s (%s): %s", zone.Name, zone.ID, body)
		}
	}

	for _, zone := range zonesInRegion(signed) {
		if strings.Contains(body, ">"+zone.Name+"<") {
			t.Errorf("response has zone %s of the signed region", zone.Name)
		}
	}
}

// CreateVpcEndpoint takes every listed service, and no two share a key.
func TestSelectEndpointServices_ListedServicesCreatable(t *testing.T) {
	t.Parallel()

	for _, region := range []string{defaultRegion, "ap-south-2", "cn-northwest-1"} {
		services, err := selectEndpointServices(region, nil, nil)
		if err != nil {
			t.Fatal(err)
		}

		seen := make(map[string]bool, len(services))

		for _, s := range services {
			if err := checkEndpointService(s.kind, s.name, region, s.region); err != nil {
				t.Errorf("%s: %s endpoint of %s: %v", region, s.kind, s.name, err)
			}

			if seen[s.key()] {
				t.Errorf("%s: %s is listed twice", region, s.key())
			}

			seen[s.key()] = true
		}
	}
}

func TestSelectEndpointServices_Names(t *testing.T) {
	t.Parallel()

	tests := map[string]struct {
		region, name string
		regions      []string
		want         []string
	}{
		"both types": {
			region: defaultRegion, name: "com.amazonaws.us-east-1.s3",
			want: []string{vpcEndpointTypeGateway, vpcEndpointTypeInterface},
		},
		"gateway only": {
			region: defaultRegion, name: "com.amazonaws.us-east-1.s3express", want: []string{vpcEndpointTypeGateway},
		},
		"unlisted": {
			region: defaultRegion, name: "com.amazonaws.us-east-1.new-service", want: []string{vpcEndpointTypeInterface},
		},
		"china prefixed": {
			region: "cn-northwest-1", name: "cn.com.amazonaws.cn-northwest-1.ecr.api",
			want: []string{vpcEndpointTypeInterface},
		},
		"no region": {region: defaultRegion, name: "com.amazonaws.iam", want: []string{vpcEndpointTypeInterface}},
		"other region": {
			region: defaultRegion, name: "com.amazonaws.ap-east-1.s3", regions: []string{"ap-east-1"},
			want: []string{vpcEndpointTypeInterface},
		},
		"not asked for":     {region: defaultRegion, name: "com.amazonaws.ap-east-1.s3"},
		"not of AWS":        {region: defaultRegion, name: "com.example.service"},
		"china name in USA": {region: defaultRegion, name: "cn.com.amazonaws.us-east-1.ecr.api"},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			services, err := selectEndpointServices(tt.region, []string{tt.name, tt.name}, tt.regions)
			if (err != nil) != (tt.want == nil) {
				t.Fatalf("error = %v, want kinds %v", err, tt.want)
			}

			var kinds []string
			for _, s := range services {
				kinds = append(kinds, s.kind)
			}

			slices.Sort(kinds)

			if !slices.Equal(kinds, tt.want) {
				t.Errorf("kinds = %v, want %v", kinds, tt.want)
			}
		})
	}
}

func TestServiceDNSName(t *testing.T) {
	t.Parallel()

	for name, want := range map[string]string{
		"com.amazonaws.us-east-1.ecr.api":             "api.ecr.us-east-1.amazonaws.com",
		"aws.api.us-east-1.qbusiness":                 "qbusiness.us-east-1.api.aws",
		"aws.sagemaker.us-east-1.notebook":            "notebook.us-east-1.sagemaker.aws",
		"com.amazonaws.s3-global.accesspoint":         "accesspoint.s3-global.amazonaws.com",
		"cn.com.amazonaws.cn-north-1.transcribe.cn":   "cn.transcribe.cn-north-1.amazonaws.com.cn",
		"cn.com.amazonaws.cn-north-1.kinesis-streams": "kinesis.cn-north-1.amazonaws.com.cn",
	} {
		region := serviceNameRegion(name, defaultRegion)
		if got := serviceDNSName(&VpcEndpoint{ServiceName: name, ServiceRegion: region}); got != want {
			t.Errorf("DNS name of %s = %s, want %s", name, got, want)
		}
	}
}

// Some services have private DNS names that their service names do not spell.
func TestPrivateDNSNames_Irregular(t *testing.T) {
	t.Parallel()

	for service, want := range map[string][]string{
		"ecr.dkr":          {"*.dkr.ecr.us-east-1.amazonaws.com"},
		"execute-api":      {"*.execute-api.us-east-1.amazonaws.com"},
		"kinesis-firehose": {"firehose.us-east-1.amazonaws.com"},
		"s3": {
			"s3.us-east-1.amazonaws.com",
			"s3-control.us-east-1.amazonaws.com",
			"s3-accesspoint.us-east-1.amazonaws.com",
		},
	} {
		got := privateDNSNames(&VpcEndpoint{ServiceName: awsServicePrefix + "us-east-1." + service, ServiceRegion: defaultRegion})
		if !slices.Equal(got, want) {
			t.Errorf("DNS names of %s = %v, want %v", service, got, want)
		}
	}
}

// The China regions name most services "cn.com.amazonaws", and lack some.
func TestInterfaceServiceNames_China(t *testing.T) {
	t.Parallel()

	names := interfaceServiceNames("cn-north-1")

	for name, want := range map[string]bool{
		"cn.com.amazonaws.cn-north-1.transcribe":               true,
		"cn.com.amazonaws.cn-north-1.transcribestreaming-fips": true,
		"com.amazonaws.cn-north-1.ssm":                         true,
		"cn.com.amazonaws.cn-north-1.ssm":                      false,
		"com.amazonaws.cn-north-1.repostspace":                 false,
		"cn.com.amazonaws.cn-north-1.repostspace":              false,
	} {
		if got := slices.Contains(names, name); got != want {
			t.Errorf("%s listed = %t, want %t", name, got, want)
		}
	}
}
