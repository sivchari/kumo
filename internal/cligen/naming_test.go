package cligen

import "testing"

func TestToKebabCase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want string
	}{
		{"QueueName", "queue-name"},
		{"QueueURL", "queue-url"},
		{"QueueOwnerAWSAccountId", "queue-owner-aws-account-id"},
		{"GetQueueUrl", "get-queue-url"},
		{"CreateQueue", "create-queue"},
		{"TopicArn", "topic-arn"},
		{"TableClass", "table-class"},
		{"KeyId", "key-id"},
		{"ShardCount", "shard-count"},
		{"MaxRecordSizeInKiB", "max-record-size-in-ki-b"},
		{"EventBusName", "event-bus-name"},
		{"CIDRBlock", "cidr-block"},
		{"VpcId", "vpc-id"},
		{"TTL", "ttl"},
		{"ID", "id"},
		{"URL", "url"},
		{"Ipv6CidrBlock", "ipv6-cidr-block"},
		{"HttpProtocolIpv6", "http-protocol-ipv6"},
		{"EnableDns64", "enable-dns64"},
		{"S3Bucket", "s3-bucket"},
		{"ExtendedS3DestinationUpdate", "extended-s3-destination-update"},
		{"EnableResourceNameDnsAAAARecordOnLaunch", "enable-resource-name-dns-aaaa-record-on-launch"},
		{"AssumeRoleWithSAML", "assume-role-with-saml"},
		{"SAMLAssertion", "saml-assertion"},
		{"MSKSourceConfiguration", "msk-source-configuration"},
		{"EnableECSManagedTags", "enable-ecs-managed-tags"},
		{"TargetGroupARNs", "target-group-arns"},
		{"ARNs", "arns"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := toKebabCase(tt.name); got != tt.want {
				t.Errorf("toKebabCase(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

func TestLegacyKebabCase(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want string
	}{
		{"TableName", "table-name"},
		{"PublicIpv4Pool", "public-ipv-4-pool"},
		{"S3Prefix", "s-3-prefix"},
		{"SAMLMetadata", "s-a-m-l-metadata"},
		{"LoadBalancerARNs", "load-balancer-a-r-ns"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := legacyKebabCase(tt.name); got != tt.want {
				t.Errorf("legacyKebabCase(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}

func TestToWords(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		want string
	}{
		{"QueueName", "Queue name"},
		{"QueueURL", "Queue url"},
		{"ShardCount", "Shard count"},
		{"Ipv6CidrBlock", "Ipv6 cidr block"},
		{"NotificationARNs", "Notification arns"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := toWords(tt.name); got != tt.want {
				t.Errorf("toWords(%q) = %q, want %q", tt.name, got, tt.want)
			}
		})
	}
}
