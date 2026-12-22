//go:build integration

package integration

import (
	"context"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/ec2"
	"github.com/aws/aws-sdk-go-v2/service/ec2/types"
	"github.com/sivchari/golden"
)

// publicAddressing is the public addressing of an instance with the addresses
// themselves, which differ on every run, replaced by what they are.
type publicAddressing struct {
	State types.InstanceStateName
	// PublicIP is none, elastic, first (the address the instance launched
	// with) or new.
	PublicIP string
	// PublicDNSName is empty, matches (the name derived from the public IP) or
	// the unexpected name.
	PublicDNSName string
	PrivateIPKept bool
}

// publicOnly is the public part of publicAddressing.
type publicOnly struct {
	State         types.InstanceStateName
	PublicIP      string
	PublicDNSName string
}

type publicIPTarget struct {
	id        string
	firstIP   string
	privateIP string
	elasticIP string
}

func runPublicIPInstance(t *testing.T, client *ec2.Client, subnetID string, public bool) *publicIPTarget {
	t.Helper()

	inst := runLaunchInstance(t, client, &ec2.RunInstancesInput{
		ImageId:      aws.String("ami-0a1b2c3d4e5f60001"),
		InstanceType: types.InstanceTypeT3Micro,
		NetworkInterfaces: []types.InstanceNetworkInterfaceSpecification{{
			DeviceIndex:              aws.Int32(0),
			SubnetId:                 aws.String(subnetID),
			AssociatePublicIpAddress: aws.Bool(public),
		}},
	}).Instances[0]

	return &publicIPTarget{
		id:        aws.ToString(inst.InstanceId),
		firstIP:   aws.ToString(inst.PublicIpAddress),
		privateIP: aws.ToString(inst.PrivateIpAddress),
	}
}

func (p *publicIPTarget) addressing(t *testing.T, client *ec2.Client) publicAddressing {
	t.Helper()

	inst := describeTestInstance(t, client, p.id)
	ip, dns := aws.ToString(inst.PublicIpAddress), aws.ToString(inst.PublicDnsName)

	out := publicAddressing{
		State:         inst.State.Name,
		PublicIP:      "new",
		PublicDNSName: dns,
		PrivateIPKept: aws.ToString(inst.PrivateIpAddress) == p.privateIP,
	}

	switch ip {
	case "":
		out.PublicIP = "none"
	case p.elasticIP:
		out.PublicIP = "elastic"
	case p.firstIP:
		out.PublicIP = "first"
	}

	if ip != "" && strings.HasPrefix(dns, "ec2-"+strings.ReplaceAll(ip, ".", "-")+".") {
		out.PublicDNSName = "matches"
	}

	return out
}

func startTestInstance(t *testing.T, client *ec2.Client, id string) {
	t.Helper()

	if _, err := client.StartInstances(t.Context(), &ec2.StartInstancesInput{InstanceIds: []string{id}}); err != nil {
		t.Fatal(err)
	}
}

// associateElasticIP associates a new Elastic IP address with the instance and
// returns the association ID.
func (p *publicIPTarget) associateElasticIP(t *testing.T, client *ec2.Client) string {
	t.Helper()

	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{Domain: types.DomainTypeVpc})
	p.elasticIP = aws.ToString(alloc.PublicIp)

	out, err := client.AssociateAddress(t.Context(), &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId,
		InstanceId:   aws.String(p.id),
	})
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		_, _ = client.DisassociateAddress(context.Background(), &ec2.DisassociateAddressInput{AssociationId: out.AssociationId})
	})

	return aws.ToString(out.AssociationId)
}

// Stopping releases the public IP address EC2 assigned, and starting assigns a
// new one.
func TestEC2_InstanceState_PublicIP(t *testing.T) {
	client := newEC2Client(t)
	subnetID := createTestSubnet(t, client, "10.74.0.0/16", "10.74.1.0/24")

	for name, public := range map[string]bool{"assigned": true, "not_assigned": false} {
		inst := runPublicIPInstance(t, client, subnetID, public)
		golden.New(t).Assert(t.Name()+"_"+name+"_launched", inst.addressing(t, client))

		stopTestInstance(t, client, inst.id)
		golden.New(t).Assert(t.Name()+"_"+name+"_stopped", inst.addressing(t, client))

		startTestInstance(t, client, inst.id)
		golden.New(t).Assert(t.Name()+"_"+name+"_started", inst.addressing(t, client))
	}
}

// Disassociating an Elastic IP address from a running instance assigns it a new
// public IP address, if it was launched with one.
func TestEC2_DisassociateAddress_PublicIP(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.77.0.0/16", "10.77.1.0/24")

	for name, public := range map[string]bool{"assigned": true, "not_assigned": false} {
		inst := runPublicIPInstance(t, client, subnetID, public)
		associationID := inst.associateElasticIP(t, client)
		golden.New(t).Assert(t.Name()+"_"+name+"_associated", inst.addressing(t, client))

		if _, err := client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{
			AssociationId: aws.String(associationID),
		}); err != nil {
			t.Fatal(err)
		}

		golden.New(t).Assert(t.Name()+"_"+name+"_disassociated", inst.addressing(t, client))
	}
}

// Releasing the disassociated Elastic IP address leaves the instance the public
// IP address the disassociation assigned.
func TestEC2_ReleaseAddress_PublicIP(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.78.0.0/16", "10.78.1.0/24")

	inst := runPublicIPInstance(t, client, subnetID, true)
	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{Domain: types.DomainTypeVpc})

	associated, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: alloc.AllocationId, InstanceId: aws.String(inst.id),
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{
		AssociationId: associated.AssociationId,
	}); err != nil {
		t.Fatal(err)
	}

	assigned := aws.ToString(describeTestInstance(t, client, inst.id).PublicIpAddress)

	if _, err := client.ReleaseAddress(ctx, &ec2.ReleaseAddressInput{AllocationId: alloc.AllocationId}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name(), inst.addressing(t, client))

	if got := aws.ToString(describeTestInstance(t, client, inst.id).PublicIpAddress); got != assigned {
		t.Errorf("public IP after the release = %q, want %q", got, assigned)
	}
}

// Moving an Elastic IP address assigns a new public IP address to the instance
// that loses it.
func TestEC2_AssociateAddress_MovePublicIP(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.79.0.0/16", "10.79.1.0/24")

	from := runPublicIPInstance(t, client, subnetID, true)
	to := runPublicIPInstance(t, client, subnetID, true)
	alloc := allocateTestAddress(t, client, &ec2.AllocateAddressInput{Domain: types.DomainTypeVpc})
	from.elasticIP, to.elasticIP = aws.ToString(alloc.PublicIp), aws.ToString(alloc.PublicIp)

	associate := func(instanceID string) {
		t.Helper()

		if _, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
			AllocationId: alloc.AllocationId, InstanceId: aws.String(instanceID),
		}); err != nil {
			t.Fatal(err)
		}
	}

	associate(from.id)
	associate(to.id)
	golden.New(t).Assert(t.Name()+"_from", from.addressing(t, client))
	golden.New(t).Assert(t.Name()+"_to", to.addressing(t, client))

	associate(from.id)
	golden.New(t).Assert(t.Name()+"_back_from", from.addressing(t, client))
	golden.New(t).Assert(t.Name()+"_back_to", to.addressing(t, client))
}

// Moving an Elastic IP address to a network interface assigns the instance that
// loses it a new public IP address.
func TestEC2_AssociateAddress_MoveToNetworkInterface(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.80.0.0/16", "10.80.1.0/24")

	inst := runPublicIPInstance(t, client, subnetID, true)
	associationID := inst.associateElasticIP(t, client)

	eni, err := client.CreateNetworkInterface(ctx, &ec2.CreateNetworkInterfaceInput{SubnetId: aws.String(subnetID)})
	if err != nil {
		t.Fatal(err)
	}

	eniID := eni.NetworkInterface.NetworkInterfaceId

	t.Cleanup(func() {
		_, _ = client.DeleteNetworkInterface(context.Background(), &ec2.DeleteNetworkInterfaceInput{NetworkInterfaceId: eniID})
	})

	addresses, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{
		Filters: []types.Filter{{Name: aws.String("association-id"), Values: []string{associationID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := client.AssociateAddress(ctx, &ec2.AssociateAddressInput{
		AllocationId: addresses.Addresses[0].AllocationId, NetworkInterfaceId: eniID,
	}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_instance", inst.addressing(t, client))

	described, err := client.DescribeNetworkInterfaces(ctx, &ec2.DescribeNetworkInterfacesInput{
		NetworkInterfaceIds: []string{aws.ToString(eniID)},
	})
	if err != nil {
		t.Fatal(err)
	}

	if got := aws.ToString(described.NetworkInterfaces[0].Association.PublicIp); got != inst.elasticIP {
		t.Errorf("public IP of the interface = %q, want %q", got, inst.elasticIP)
	}
}

// Terminating leaves the instance no public address, whether EC2 assigned it or
// it was Elastic.
func TestEC2_InstanceState_TerminatePublicIP(t *testing.T) {
	client := newEC2Client(t)
	subnetID := createTestSubnet(t, client, "10.76.0.0/16", "10.76.1.0/24")

	for name, prepare := range map[string]func(*testing.T, *publicIPTarget){
		"running": func(*testing.T, *publicIPTarget) {},
		"stopped": func(t *testing.T, inst *publicIPTarget) { stopTestInstance(t, client, inst.id) },
		"elastic": func(t *testing.T, inst *publicIPTarget) { inst.associateElasticIP(t, client) },
	} {
		inst := runPublicIPInstance(t, client, subnetID, true)
		prepare(t, inst)
		terminateTestInstance(t, client, inst.id)

		got := inst.addressing(t, client)
		golden.New(t).Assert(t.Name()+"_"+name, publicOnly{got.State, got.PublicIP, got.PublicDNSName})
	}
}

// An Elastic IP address stays associated through a stop and a start. Once it is
// disassociated, a start assigns a public IP address again.
func TestEC2_InstanceState_ElasticIP(t *testing.T) {
	client := newEC2Client(t)
	ctx := t.Context()
	subnetID := createTestSubnet(t, client, "10.75.0.0/16", "10.75.1.0/24")

	inst := runPublicIPInstance(t, client, subnetID, true)
	associationID := inst.associateElasticIP(t, client)

	stopTestInstance(t, client, inst.id)
	golden.New(t).Assert(t.Name()+"_stopped", inst.addressing(t, client))

	described, err := client.DescribeAddresses(ctx, &ec2.DescribeAddressesInput{
		Filters: []types.Filter{{Name: aws.String("association-id"), Values: []string{associationID}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	if len(described.Addresses) != 1 || aws.ToString(described.Addresses[0].InstanceId) != inst.id {
		t.Errorf("association %s of the stopped instance = %+v", associationID, described.Addresses)
	}

	startTestInstance(t, client, inst.id)
	golden.New(t).Assert(t.Name()+"_started", inst.addressing(t, client))

	stopTestInstance(t, client, inst.id)

	if _, err := client.DisassociateAddress(ctx, &ec2.DisassociateAddressInput{AssociationId: aws.String(associationID)}); err != nil {
		t.Fatal(err)
	}

	golden.New(t).Assert(t.Name()+"_disassociated", inst.addressing(t, client))

	startTestInstance(t, client, inst.id)
	golden.New(t).Assert(t.Name()+"_started_without", inst.addressing(t, client))
}
