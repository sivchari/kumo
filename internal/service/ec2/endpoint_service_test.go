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

// TestEndpointDNSNames checks the DNS names that service names spell, and the
// private ones that they do not.
func TestEndpointDNSNames(t *testing.T) {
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
			t.Errorf("private DNS names of %s = %v, want %v", service, got, want)
		}
	}
}
