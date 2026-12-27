package server

import (
	"encoding/json"
	"net/http"
	"slices"
	"testing"

	"github.com/sivchari/kumo/internal/service/documentdb"
	"github.com/sivchari/kumo/internal/service/neptune"
	"github.com/sivchari/kumo/internal/service/rds"
)

// The ARNs of the instances savedRDSNamesake and savedNeptuneNamesake hold.
const (
	savedRDSDB     = "arn:aws:rds:us-east-1:000000000000:db:mydb"
	savedNeptuneDB = "arn:aws:rds:us-east-1:000000000000:db:MyDB"
)

// Earlier versions kept the case of identifiers, so saved data can hold "mydb"
// in one service and "MyDB" in another.
const (
	savedRDSNamesake = `{
		"instances": {"mydb": {"DBInstanceIdentifier": "mydb", "DBInstanceClass": "db.r5.large",
			"DBInstanceArn": "arn:aws:rds:us-east-1:000000000000:db:mydb"}},
		"clusters": {"mydb": {"DBClusterIdentifier": "mydb", "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:mydb"}}
	}`
	savedNeptuneNamesake = `{
		"instances": {"MyDB": {"DBInstanceIdentifier": "MyDB", "DBInstanceClass": "db.r5.large",
			"DBInstanceArn": "arn:aws:rds:us-east-1:000000000000:db:MyDB"}},
		"clusters": {"MyDB": {"DBClusterIdentifier": "MyDB", "DBClusterArn": "arn:aws:rds:us-east-1:000000000000:cluster:MyDB"}}
	}`
)

func newSavedNamesakeServer(t *testing.T) *Server {
	t.Helper()

	rdsStorage, neptuneStorage := rds.NewMemoryStorage(), neptune.NewMemoryStorage()

	for state, storage := range map[string]json.Unmarshaler{savedRDSNamesake: rdsStorage, savedNeptuneNamesake: neptuneStorage} {
		if err := json.Unmarshal([]byte(state), storage); err != nil {
			t.Fatal(err)
		}
	}

	return newServerHolding(rdsStorage, neptuneStorage, documentdb.NewMemoryStorage())
}

// A request spelling one of the saved namesakes exactly means that one, and any
// other spelling is ambiguous.
func TestQueryDispatcher_SharedSigningName_SavedNamesakes(t *testing.T) {
	t.Parallel()

	const otherARN = "arn:aws:rds:us-east-1:000000000000:db:MYDB"

	modify := func(id string) sharedCall {
		return clusterCall(modifyInstance, "", sharedInstance, id, sharedClass, "db.r5.xlarge")
	}
	tag := func(arn string) sharedCall {
		return tagCall("AddTagsToResource", arn, "Tags.Tag.1.Key", "env", "Tags.Tag.1.Value", "test")
	}

	tests := []struct {
		name string
		call sharedCall
		code string
		arns []string
	}{
		{name: "modify the rds instance", call: modify("mydb"), arns: []string{savedRDSDB}},
		{name: "modify the neptune instance", call: modify("MyDB"), arns: []string{savedNeptuneDB}},
		{name: "modify neither", call: modify("MYDB"), code: ambiguous},
		{name: "modify the neptune cluster", call: clusterCall(modifyCluster, "MyDB"), arns: []string{"arn:aws:rds:us-east-1:000000000000:cluster:MyDB"}},
		{name: "modify neither cluster", call: clusterCall(modifyCluster, "MYDB"), code: ambiguous},
		{name: "delete neither cluster", call: clusterCall(deleteCluster, "MYDB", "SkipFinalSnapshot", "true"), code: ambiguous},
		{name: "tag neither", call: tag(otherARN), code: ambiguous},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reply := tt.call.send(t, newSavedNamesakeServer(t))
			got := slices.Concat(reply.arns, reply.instances)

			if reply.code != tt.code || !slices.Equal(got, tt.arns) {
				t.Errorf("status %d code %q %s, ARNs %v, want code %q ARNs %v", reply.status, reply.code, reply.message, got, tt.code, tt.arns)
			}
		})
	}
}

// An ARN spelling one of the saved namesakes exactly reaches its tags, even
// from a client naming the other service.
func TestQueryDispatcher_SharedSigningName_SavedNamesakeTags(t *testing.T) {
	t.Parallel()

	for _, userAgent := range []string{"", rdsAPI, neptuneAPI} {
		srv := newSavedNamesakeServer(t)

		add := tagCall("AddTagsToResource", savedNeptuneDB, "Tags.Tag.1.Key", "env", "Tags.Tag.1.Value", "test").as(userAgent)
		if reply := add.send(t, srv); reply.status != http.StatusOK {
			t.Fatalf("add, %q: status %d %s %s", userAgent, reply.status, reply.code, reply.message)
		}

		list := tagCall("ListTagsForResource", savedNeptuneDB).as(neptuneAPI)
		if reply := list.send(t, srv); !slices.Equal(reply.tags, []string{"test"}) {
			t.Errorf("neptune tags after %q added: %v", userAgent, reply.tags)
		}
	}
}
