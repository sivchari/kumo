package rds

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func decodeBody[T any](t *testing.T, body string) T {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))

	var got T
	if err := readQueryRequest(req, &got); err != nil {
		t.Fatalf("readQueryRequest: %v", err)
	}

	return got
}

// The bodies below are what the Query dispatcher produces for the form
// fields named in each test.

func TestReadQueryRequest_RegroupsRDSLists(t *testing.T) {
	t.Parallel()

	got := decodeBody[CreateDBSubnetGroupInput](t, `{
		"DBSubnetGroupName": "grp",
		"DBSubnetGroupDescription": "d",
		"SubnetIds.SubnetIdentifiers": ["subnet-a", "subnet-b"],
		"Tags.Tag.2.Key": "env",
		"Tags.Tag.2.Value": "prod",
		"Tags.Tag.1.Key": "team",
		"Tags.Tag.1.Value": "core"
	}`)

	want := CreateDBSubnetGroupInput{
		DBSubnetGroupName:        "grp",
		DBSubnetGroupDescription: "d",
		SubnetIDs:                []string{testSubnetA, testSubnetB},
		Tags:                     []Tag{{Key: "team", Value: "core"}, {Key: "env", Value: "prod"}},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestReadQueryRequest_StringFieldsAcceptNumbersAndBooleans(t *testing.T) {
	t.Parallel()

	got := decodeBody[CreateDBSubnetGroupInput](t, `{
		"DBSubnetGroupName": 123,
		"DBSubnetGroupDescription": true,
		"SubnetIds.SubnetIdentifiers": ["subnet-a"],
		"Tags.Tag.1.Key": 42,
		"Tags.Tag.1.Value": 100,
		"Tags.Tag.2.Key": "enabled",
		"Tags.Tag.2.Value": false
	}`)

	if got.DBSubnetGroupName != "123" || got.DBSubnetGroupDescription != "true" {
		t.Errorf("name/description = %q/%q, want 123/true", got.DBSubnetGroupName, got.DBSubnetGroupDescription)
	}

	want := []Tag{{Key: "42", Value: "100"}, {Key: "enabled", Value: "false"}}
	if !reflect.DeepEqual(got.Tags, want) {
		t.Errorf("tags = %+v, want %+v", got.Tags, want)
	}
}

func TestReadQueryRequest_NonStringFieldsKeepTheirType(t *testing.T) {
	t.Parallel()

	got := decodeBody[CreateDBInstanceInput](t, `{
		"DBInstanceIdentifier": "db",
		"MasterUserPassword": 12345678,
		"AllocatedStorage": 20,
		"MultiAZ": true,
		"VpcSecurityGroupIds.VpcSecurityGroupIds": ["sg-1"]
	}`)

	if got.MasterUserPassword != "12345678" || got.AllocatedStorage != 20 || !got.MultiAZ {
		t.Errorf("got %+v", got)
	}

	if !slices.Equal(got.VpcSecurityGroupIDs, []string{"sg-1"}) {
		t.Errorf("VpcSecurityGroupIDs = %v", got.VpcSecurityGroupIDs)
	}
}

// The SDKs send an empty list as its name with an empty value.
func TestReadQueryRequest_EmptyList(t *testing.T) {
	t.Parallel()

	got := decodeBody[CreateDBSubnetGroupInput](t, `{"DBSubnetGroupName": "", "Tags": ""}`)

	if got.DBSubnetGroupName != "" || got.Tags == nil || len(got.Tags) != 0 {
		t.Errorf("got %+v, want an empty name and an empty tag list", got)
	}
}

func TestReadQueryRequest_TagKeys(t *testing.T) {
	t.Parallel()

	got := decodeBody[RemoveTagsFromResourceInput](t, `{"ResourceName": "arn", "TagKeys": ["a", 7]}`)

	if want := []string{"a", "7"}; !slices.Equal(got.TagKeys, want) {
		t.Errorf("TagKeys = %v, want %v", got.TagKeys, want)
	}
}
