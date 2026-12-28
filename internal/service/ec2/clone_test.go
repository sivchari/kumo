package ec2

import (
	"encoding/json"
	"reflect"
	"testing"
)

// heldID is the ID of each resource of heldStorage.
const heldID = "held"

// fill gives every reference a value can reach something to hold.
func fill(v reflect.Value, depth int) {
	if !v.CanSet() || depth > 6 {
		return
	}

	switch kind := v.Kind(); {
	case kind == reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i), depth+1)
		}
	case kind == reflect.Pointer && v.IsNil():
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem(), depth+1)
	case kind == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0), depth+1)
	case kind == reflect.Map:
		key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
		fill(key, depth+1)
		fill(value, depth+1)
		v.Set(reflect.MakeMap(v.Type()))
		v.SetMapIndex(key, value)
	case kind == reflect.String:
		v.SetString(heldID)
	}
}

// scramble changes in place everything a value can reach.
func scramble(v reflect.Value) {
	switch kind := v.Kind(); {
	case kind == reflect.Struct:
		for i := range v.NumField() {
			scramble(v.Field(i))
		}
	case kind == reflect.Pointer && !v.IsNil():
		scramble(v.Elem())
	case kind == reflect.Slice:
		for i := range v.Len() {
			scramble(v.Index(i))
		}
	case kind == reflect.Map:
		for _, key := range v.MapKeys() {
			value := reflect.New(v.Type().Elem()).Elem()
			value.Set(v.MapIndex(key))
			scramble(value)
			v.SetMapIndex(key, value)
		}
	case kind == reflect.String && v.CanSet():
		v.SetString("changed")
	}
}

// hold puts a filled value into the resources.
func hold[T any](resources map[string]*T) *T {
	resource := new(T)
	fill(reflect.ValueOf(resource).Elem(), 0)
	resources[heldID] = resource

	return resource
}

// heldStorage returns a storage with one resource of each kind, every field of
// which holds something.
func heldStorage() *MemoryStorage {
	s := NewMemoryStorage()

	instance := hold(s.Instances)
	hold(s.Reservations).Instances = []*Instance{instance}

	hold(s.SecurityGroups)
	hold(s.KeyPairs)
	hold(s.Vpcs)
	hold(s.Subnets)
	hold(s.InternetGateways)
	hold(s.RouteTables)
	hold(s.NatGateways)
	hold(s.NetworkACLs)
	hold(s.Addresses)
	hold(s.NetworkInterfaces)
	hold(s.Volumes)
	hold(s.Snapshots)
	// A version never changes once made, so copies may share them.
	hold(s.LaunchTemplates).Versions = map[int64]*LaunchTemplateVersion{1: nil}
	hold(s.VpcEndpoints)
	hold(s.EgressOnlyInternetGateways)

	return s
}

// describers returns the reads of the storage by name.
func describers(t *testing.T, s *MemoryStorage) map[string]func() (any, error) {
	t.Helper()

	ctx := t.Context()

	return map[string]func() (any, error){
		"instances":          func() (any, error) { return s.DescribeInstances(ctx, nil) },
		"instances by ID":    func() (any, error) { return s.DescribeInstances(ctx, []string{heldID}) },
		"instance attribute": func() (any, error) { return s.DescribeInstanceAttribute(ctx, heldID) },
		"security groups":    func() (any, error) { return s.DescribeSecurityGroups(ctx, nil, nil) },
		"rules":              func() (any, error) { return s.DescribeSecurityGroupRules(ctx) },
		"key pairs":          func() (any, error) { return s.DescribeKeyPairs(ctx, nil, nil) },
		"VPCs":               func() (any, error) { return s.DescribeVpcs(ctx, nil) },
		"subnets":            func() (any, error) { return s.DescribeSubnets(ctx, nil) },
		"internet gateways":  func() (any, error) { return s.DescribeInternetGateways(ctx, nil) },
		"route tables":       func() (any, error) { return s.DescribeRouteTables(ctx, nil) },
		"NAT gateways":       func() (any, error) { return s.DescribeNatGateways(ctx, nil) },
		"network ACLs":       func() (any, error) { return s.DescribeNetworkACLs(ctx, nil) },
		"addresses":          func() (any, error) { return s.DescribeAddresses(ctx, nil, nil) },
		"network interfaces": func() (any, error) { return s.DescribeNetworkInterfaces(ctx, nil) },
		"volumes":            func() (any, error) { return s.DescribeVolumes(ctx, nil) },
		"snapshots":          func() (any, error) { return s.DescribeSnapshots(ctx, &DescribeSnapshotsRequest{}) },
		"launch templates":   func() (any, error) { return s.DescribeLaunchTemplates(ctx, nil, nil) },
		"VPC endpoints":      func() (any, error) { return s.DescribeVpcEndpoints(ctx, nil) },
		"egress-only":        func() (any, error) { return s.DescribeEgressOnlyInternetGateways(ctx, nil) },
	}
}

// TestDescribe_ReturnsCopies checks that nothing a Describe returns is shared
// with the stored state, which later requests change in place while the
// response is written.
func TestDescribe_ReturnsCopies(t *testing.T) {
	t.Parallel()

	describes := describers(t, heldStorage())

	read := func(name string) (any, string) {
		got, err := describes[name]()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		data, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		return got, string(data)
	}

	for name := range describes {
		got, before := read(name)
		if before == "[]" {
			t.Errorf("%s: described nothing", name)
		}

		scramble(reflect.ValueOf(got))

		if _, after := read(name); after != before {
			t.Errorf("%s: a change to the result reached the stored state:\n%s\nwas\n%s", name, after, before)
		}
	}
}
