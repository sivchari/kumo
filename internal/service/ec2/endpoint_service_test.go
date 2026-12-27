package ec2

import (
	"slices"
	"testing"
)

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
		"cn.com.amazonaws.cn-north-1.kinesis-streams": "kinesis-streams.cn-north-1.amazonaws.com.cn",
	} {
		region := serviceNameRegion(name, defaultRegion)
		if got := serviceDNSName(&VpcEndpoint{ServiceName: name, ServiceRegion: region}); got != want {
			t.Errorf("DNS name of %s = %s, want %s", name, got, want)
		}
	}
}
