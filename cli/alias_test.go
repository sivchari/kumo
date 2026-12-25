package cli

import (
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// renamedFlags lists every flag whose name changed to the AWS CLI's, one per
// line: service, command, earlier name, current name.
const renamedFlags = `
acm-pca create-certificate-authority-audit-report s-3-bucket-name s3-bucket-name
autoscaling attach-load-balancer-target-groups target-group-a-r-ns target-group-arns
autoscaling create-auto-scaling-group target-group-a-r-ns target-group-arns
autoscaling detach-load-balancer-target-groups target-group-a-r-ns target-group-arns
cloudformation create-stack notification-a-r-ns notification-arns
cloudformation update-stack notification-a-r-ns notification-arns
dynamodb export-table-to-point-in-time s-3-bucket s3-bucket
dynamodb export-table-to-point-in-time s-3-bucket-owner s3-bucket-owner
dynamodb export-table-to-point-in-time s-3-prefix s3-prefix
dynamodb export-table-to-point-in-time s-3-sse-algorithm s3-sse-algorithm
dynamodb export-table-to-point-in-time s-3-sse-kms-key-id s3-sse-kms-key-id
dynamodb import-table s-3-bucket-source s3-bucket-source
ec2 allocate-address customer-owned-ipv-4-pool customer-owned-ipv4-pool
ec2 allocate-address public-ipv-4-pool public-ipv4-pool
ec2 associate-route-table public-ipv-4-pool public-ipv4-pool
ec2 create-network-acl-entry ipv-6-cidr-block ipv6-cidr-block
ec2 create-network-interface enable-primary-ipv-6 enable-primary-ipv6
ec2 create-network-interface ipv-4-prefix-count ipv4-prefix-count
ec2 create-network-interface ipv-4-prefixes ipv4-prefixes
ec2 create-network-interface ipv-6-address-count ipv6-address-count
ec2 create-network-interface ipv-6-addresses ipv6-addresses
ec2 create-network-interface ipv-6-prefix-count ipv6-prefix-count
ec2 create-network-interface ipv-6-prefixes ipv6-prefixes
ec2 create-route destination-ipv-6-cidr-block destination-ipv6-cidr-block
ec2 create-subnet ipv-4-ipam-pool-id ipv4-ipam-pool-id
ec2 create-subnet ipv-4-netmask-length ipv4-netmask-length
ec2 create-subnet ipv-6-cidr-block ipv6-cidr-block
ec2 create-subnet ipv-6-ipam-pool-id ipv6-ipam-pool-id
ec2 create-subnet ipv-6-native ipv6-native
ec2 create-subnet ipv-6-netmask-length ipv6-netmask-length
ec2 create-vpc amazon-provided-ipv-6-cidr-block amazon-provided-ipv6-cidr-block
ec2 create-vpc ipv-4-ipam-pool-id ipv4-ipam-pool-id
ec2 create-vpc ipv-4-netmask-length ipv4-netmask-length
ec2 create-vpc ipv-6-cidr-block ipv6-cidr-block
ec2 create-vpc ipv-6-cidr-block-network-border-group ipv6-cidr-block-network-border-group
ec2 create-vpc ipv-6-ipam-pool-id ipv6-ipam-pool-id
ec2 create-vpc ipv-6-netmask-length ipv6-netmask-length
ec2 create-vpc ipv-6-pool ipv6-pool
ec2 delete-route destination-ipv-6-cidr-block destination-ipv6-cidr-block
ec2 modify-instance-metadata-options http-protocol-ipv-6 http-protocol-ipv6
ec2 modify-subnet-attribute assign-ipv-6-address-on-creation assign-ipv6-address-on-creation
ec2 modify-subnet-attribute customer-owned-ipv-4-pool customer-owned-ipv4-pool
ec2 modify-subnet-attribute enable-dns-64 enable-dns64
ec2 modify-subnet-attribute enable-resource-name-dns-a-a-a-a-record-on-launch enable-resource-name-dns-aaaa-record-on-launch
ec2 replace-network-acl-entry ipv-6-cidr-block ipv6-cidr-block
ec2 replace-route destination-ipv-6-cidr-block destination-ipv6-cidr-block
ec2 run-instances enable-primary-ipv-6 enable-primary-ipv6
ec2 run-instances ipv-6-address-count ipv6-address-count
ec2 run-instances ipv-6-addresses ipv6-addresses
ecs create-service enable-e-c-s-managed-tags enable-ecs-managed-tags
ecs run-task enable-e-c-s-managed-tags enable-ecs-managed-tags
ecs update-service enable-e-c-s-managed-tags enable-ecs-managed-tags
firehose create-delivery-stream extended-s-3-destination-configuration extended-s3-destination-configuration
firehose create-delivery-stream m-s-k-source-configuration msk-source-configuration
firehose create-delivery-stream s-3-destination-configuration s3-destination-configuration
firehose update-destination extended-s-3-destination-update extended-s3-destination-update
firehose update-destination s-3-destination-update s3-destination-update
sts assume-role-with-saml s-a-m-l-assertion saml-assertion
sts assume-role-with-s-a-m-l s-a-m-l-assertion saml-assertion
`

// findCommand returns the command under root that path runs.
func findCommand(t *testing.T, root *cobra.Command, path ...string) *cobra.Command {
	t.Helper()

	cmd, rest, err := root.Find(path)
	if err != nil || len(rest) != 0 {
		t.Fatalf("command %q not found: %v %v", path, rest, err)
	}

	return cmd
}

// The tests here do not run in parallel: NewRootCmd binds its flags to package
// variables.
func TestAliasFlags_EarlierFlagNames(t *testing.T) {
	root := NewRootCmd()

	for _, line := range strings.Split(strings.TrimSpace(renamedFlags), "\n") {
		fields := strings.Fields(line)
		service, command, old, current := fields[0], fields[1], fields[2], fields[3]

		t.Run(line, func(t *testing.T) {
			cmd := findCommand(t, root, service, command)

			flag := cmd.Flags().Lookup(current)
			if flag == nil || flag.Name != current {
				t.Fatalf("--%s is not the name of a flag", current)
			}

			if got := cmd.Flags().Lookup(old); got != flag {
				t.Errorf("--%s = %v, want the flag --%s", old, got, current)
			}

			// "true" is accepted by boolean, string and list flags; the
			// others take a number.
			value := "true"
			if strings.HasPrefix(flag.Value.Type(), "int") {
				value = "1"
			}

			if err := cmd.ParseFlags([]string{"--" + old + "=" + value}); err != nil {
				t.Fatalf("parse --%s: %v", old, err)
			}

			if !cmd.Flags().Changed(current) {
				t.Errorf("--%s did not set --%s", old, current)
			}

			if strings.Contains(cmd.UsageString(), "--"+old+" ") {
				t.Errorf("help lists --%s", old)
			}
		})
	}
}

func TestRenamedCommand_EarlierCommandName(t *testing.T) {
	const (
		service = "sts"
		earlier = "assume-role-with-s-a-m-l"
		current = "assume-role-with-saml"
	)

	root := NewRootCmd()

	if cmd := findCommand(t, root, service, earlier); cmd.Name() != earlier || !cmd.Hidden {
		t.Errorf("got %q (hidden %t), want a hidden %s", cmd.Name(), cmd.Hidden, earlier)
	}

	if cmd := findCommand(t, root, service, current); cmd.Hidden {
		t.Errorf("%s is hidden", current)
	}

	usage := findCommand(t, root, service).UsageString()
	if strings.Contains(usage, earlier) || !strings.Contains(usage, current) {
		t.Errorf("sts help lists the wrong name:\n%s", usage)
	}
}
