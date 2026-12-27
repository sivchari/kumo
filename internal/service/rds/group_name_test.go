package rds

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// savedGroups is state with subnet group names as given, as versions that did
// not lowercase them saved it.
const savedGroups = `{
	"subnetGroups": {
		"Saved-Group": {"DBSubnetGroupName": "Saved-Group", "DBSubnetGroupArn": "arn:aws:rds:us-east-1:000000000000:subgrp:Saved-Group"},
		"Pair": {"DBSubnetGroupName": "Pair"},
		"pair": {"DBSubnetGroupName": "pair"}
	},
	"parameterGroups": {"my-params": {"DBParameterGroupName": "my-params",
		"DBParameterGroupArn": "arn:aws:rds:us-east-1:000000000000:pg:my-params"}}
}`

// savedGroupName is the spelling savedGroups holds.
const savedGroupName = "Saved-Group"

// callRDS sends body to handler and returns the response body.
func callRDS(t *testing.T, handler http.HandlerFunc, body string) string {
	t.Helper()

	rec := httptest.NewRecorder()
	handler(rec, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body)))

	return rec.Body.String()
}

func loadSavedGroups(t *testing.T) (*Service, *MemoryStorage) {
	t.Helper()

	storage := NewMemoryStorage()
	if err := json.Unmarshal([]byte(savedGroups), storage); err != nil {
		t.Fatal(err)
	}

	return New(storage), storage
}

func TestService_SavedSubnetGroups_AnyCase(t *testing.T) {
	t.Parallel()

	svc, _ := loadSavedGroups(t)

	for asked, want := range map[string]string{
		savedGroupName: savedGroupName,
		"saved-group":  savedGroupName,
		"Pair":         "Pair",
		"pair":         "pair",
	} {
		got := callRDS(t, svc.DescribeDBSubnetGroups, `{"DBSubnetGroupName": "`+asked+`"}`)
		if !strings.Contains(got, "<DBSubnetGroupName>"+want+"</DBSubnetGroupName>") {
			t.Errorf("DescribeDBSubnetGroups(%q) = %s, want %q", asked, got, want)
		}
	}

	exists := callRDS(t, svc.CreateDBSubnetGroup, `{"DBSubnetGroupName": "SAVED-GROUP", "DBSubnetGroupDescription": "d", "SubnetIds": ["subnet-1"]}`)
	if !strings.Contains(exists, "DBSubnetGroupAlreadyExists") {
		t.Errorf("CreateDBSubnetGroup = %s, want DBSubnetGroupAlreadyExists", exists)
	}
}

// An instance and a cluster name a saved subnet group in any case, and keep it
// from being deleted.
func TestService_SavedSubnetGroups_References(t *testing.T) {
	t.Parallel()

	svc, storage := loadSavedGroups(t)
	ctx := t.Context()

	callRDS(t, svc.CreateDBInstance, `{"DBInstanceIdentifier": "db", "DBInstanceClass": "db.t3.micro", "Engine": "mysql", "DBSubnetGroupName": "SAVED-GROUP"}`)
	callRDS(t, svc.CreateDBCluster, `{"DBClusterIdentifier": "cluster", "Engine": "aurora-mysql", "DBSubnetGroupName": "saved-group"}`)

	instances, err := storage.DescribeDBInstances(ctx, "db")
	if err != nil || instances[0].DBSubnetGroupName != savedGroupName {
		t.Errorf("instance = %+v, %v", instances, err)
	}

	clusters, err := storage.DescribeDBClusters(ctx, "cluster")
	if err != nil || clusters[0].DBSubnetGroupName != savedGroupName {
		t.Errorf("cluster = %+v, %v", clusters, err)
	}

	if got := callRDS(t, svc.DeleteDBSubnetGroup, `{"DBSubnetGroupName": "saved-group"}`); !strings.Contains(got, "InvalidDBSubnetGroupStateFault") {
		t.Errorf("DeleteDBSubnetGroup in use = %s", got)
	}
}

// The name in the ARN of a group is taken in any case.
func TestMemoryStorage_GroupTags_AnyCase(t *testing.T) {
	t.Parallel()

	_, storage := loadSavedGroups(t)

	for _, arn := range []string{
		"arn:aws:rds:us-east-1:000000000000:subgrp:saved-group",
		"arn:aws:rds:us-east-1:000000000000:pg:MY-Params",
	} {
		if _, err := storage.ListTagsForResource(t.Context(), arn); err != nil {
			t.Errorf("ListTagsForResource(%q): %v", arn, err)
		}
	}
}
