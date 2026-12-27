package server

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/sivchari/kumo/internal/service/rdsapi"
)

const (
	describeSnapshots = "DescribeDBClusterSnapshots"
	deleteSnapshot    = "DeleteDBClusterSnapshot"
	finalSnapshot     = "FinalDBSnapshotIdentifier"
	skipSnapshot      = "SkipFinalSnapshot"
)

// takeFinalSnapshot creates a cluster of engine and deletes it with a final
// snapshot of the same name.
func takeFinalSnapshot(t *testing.T, srv *Server, id, engine string) {
	t.Helper()

	for _, call := range []sharedCall{
		clusterCall(createCluster, id, sharedEngine, engine),
		clusterCall(deleteCluster, id, finalSnapshot, id),
	} {
		if reply := call.send(t, srv); reply.status != http.StatusOK {
			t.Fatalf("%s %s: status %d %s: %s", call.params["Action"], id, reply.status, reply.code, reply.message)
		}
	}
}

// The DB cluster snapshots of the three services are one list to a request that
// names none of them, paged in the order of their identifiers.
func TestQueryDispatcher_SharedSigningName_ClusterSnapshotPages(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)
	engines := []string{engineMySQL, engineNeptune, engineDocDB}

	want := make([]string, 0, rdsapi.MinMaxRecords+4)

	for i := range rdsapi.MinMaxRecords + 4 {
		id := fmt.Sprintf("snap-%02d", i)
		takeFinalSnapshot(t, srv, id, engines[i%len(engines)])

		want = append(want, id)
	}

	first := clusterCall(describeSnapshots, "", "MaxRecords", "20").send(t, srv)
	if first.status != http.StatusOK || first.marker == "" {
		t.Fatalf("first page: status %d %s marker %q", first.status, first.code, first.marker)
	}

	rest := clusterCall(describeSnapshots, "", "MaxRecords", "20", "Marker", first.marker).send(t, srv)
	if rest.status != http.StatusOK || rest.marker != "" {
		t.Fatalf("last page: status %d %s marker %q", rest.status, rest.code, rest.marker)
	}

	if got := slices.Concat(first.snapshots, rest.snapshots); !slices.Equal(got, want) {
		t.Errorf("snapshots = %v, want %v", got, want)
	}
}

// A call naming a DB cluster snapshot, or nothing but the action, reaches the
// service it concerns.
func TestQueryDispatcher_SharedSigningName_ClusterSnapshotCalls(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call sharedCall
		code string
		want []string
	}{
		{name: "describe by identifier", call: clusterCall(describeSnapshots, "", rdsapi.ParamClusterSnapshot, idNeptune), want: []string{idNeptune}},
		{name: "describe by cluster", call: clusterCall(describeSnapshots, idDocDB), want: []string{idDocDB}},
		{name: "delete", call: clusterCall(deleteSnapshot, "", rdsapi.ParamClusterSnapshot, idDocDB), want: []string{idDocDB}},
		{name: "delete unknown", call: clusterCall(deleteSnapshot, "", rdsapi.ParamClusterSnapshot, idUnknown), code: rdsapi.CodeClusterSnapshotNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newRDSFamilyServer(t)
			takeFinalSnapshot(t, srv, idNeptune, engineNeptune)
			takeFinalSnapshot(t, srv, idDocDB, engineDocDB)

			reply := tt.call.send(t, srv)
			if reply.code != tt.code || !slices.Equal(reply.snapshots, tt.want) {
				t.Errorf("status %d code %q snapshots %v, want code %q snapshots %v", reply.status, reply.code, reply.snapshots, tt.code, tt.want)
			}
		})
	}
}

// A listing by DB cluster also lists the snapshots of a deleted cluster, though
// another service has a live one of that name.
func TestQueryDispatcher_SharedSigningName_SnapshotsOfDeletedCluster(t *testing.T) {
	t.Parallel()

	const id = "shared"

	srv := newRDSFamilyServer(t)
	takeFinalSnapshot(t, srv, id, engineMySQL)

	if reply := clusterCall(createCluster, id, sharedEngine, engineNeptune).send(t, srv); reply.status != http.StatusOK {
		t.Fatalf("create the Neptune cluster: status %d %s: %s", reply.status, reply.code, reply.message)
	}

	reply := clusterCall(describeSnapshots, id).send(t, srv)
	if !slices.Equal(reply.snapshots, []string{id}) {
		t.Errorf("status %d code %q snapshots %v, want %v", reply.status, reply.code, reply.snapshots, []string{id})
	}
}

// A call naming a DB cluster snapshot that several services have reaches none of
// them, in whatever case it names it, unless it says which service it means.
func TestQueryDispatcher_SharedSigningName_SnapshotNamesakes(t *testing.T) {
	t.Parallel()

	const id = "twin"

	tests := []struct {
		name    string
		engines []string
		ask     string
	}{
		{name: "all three", engines: []string{engineMySQL, engineNeptune, engineDocDB}, ask: id},
		{name: "neptune and docdb", engines: []string{engineNeptune, engineDocDB}, ask: id},
		{name: "rds and neptune in another case", engines: []string{engineMySQL, engineNeptune}, ask: "TWIN"},
		{name: "neptune and docdb in another case", engines: []string{engineNeptune, engineDocDB}, ask: "Twin"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newRDSFamilyServer(t)
			for _, engine := range tt.engines {
				takeFinalSnapshot(t, srv, id, engine)
			}

			for _, action := range []string{describeSnapshots, deleteSnapshot} {
				reply := clusterCall(action, "", rdsapi.ParamClusterSnapshot, tt.ask).send(t, srv)
				if reply.code != "AmbiguousAction" || len(reply.snapshots) != 0 {
					t.Errorf("%s: status %d code %q snapshots %v, want AmbiguousAction", action, reply.status, reply.code, reply.snapshots)
				}
			}

			if reply := clusterCall(describeSnapshots, "").send(t, srv); len(reply.snapshots) != len(tt.engines) {
				t.Errorf("snapshots left = %v, want %d", reply.snapshots, len(tt.engines))
			}

			named := clusterCall(deleteSnapshot, "", rdsapi.ParamClusterSnapshot, tt.ask).as("api/neptune#1.0.0")
			if reply := named.send(t, srv); reply.status != http.StatusOK {
				t.Errorf("delete naming Neptune: status %d %s: %s", reply.status, reply.code, reply.message)
			}
		})
	}
}

// A request that is not even signed goes to RDS, which had the calls first.
func TestQueryDispatcher_SharedSigningName_UnsignedClusterSnapshots(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)
	takeFinalSnapshot(t, srv, idAurora, engineMySQL)

	call := clusterCall(describeSnapshots, "")
	call.unsigned = true

	if reply := call.send(t, srv); !slices.Equal(reply.snapshots, []string{idAurora}) {
		t.Errorf("status %d code %q snapshots %v, want %v", reply.status, reply.code, reply.snapshots, []string{idAurora})
	}
}

// A DocumentDB instance is a member of a cluster, which "aws rds" cannot take a
// final DB snapshot of either.
func TestQueryDispatcher_SharedSigningName_DocDBInstanceSnapshot(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)
	createClusters(t, srv)

	create := clusterCall("CreateDBInstance", idDocDB, sharedInstance, idInstance, sharedClass, "db.r5.large", sharedEngine, engineDocDB)
	if reply := create.send(t, srv); reply.status != http.StatusOK {
		t.Fatalf("create instance: status %d %s: %s", reply.status, reply.code, reply.message)
	}

	reply := clusterCall("DeleteDBInstance", "", sharedInstance, idInstance, finalSnapshot, idUnknown).send(t, srv)
	if want := "InvalidParameterCombination"; reply.code != want {
		t.Errorf("code = %q, want %q", reply.code, want)
	}
}

func TestPageSnapshots(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		ids   []string
		size  string
		more  bool
		want  []string
		after string
	}{
		{name: "all fit", ids: []string{"b", "a"}, size: "2", want: []string{"a", "b"}},
		{name: "cut", ids: []string{"c", "a", "b"}, size: "2", want: []string{"a", "b"}, after: "b"},
		{name: "a service has more", ids: []string{"a", "b"}, size: "2", more: true, want: []string{"a", "b"}, after: "b"},
		{name: "a name two services have", ids: []string{"a", "b", "b"}, size: "2", want: []string{"a"}, after: "a"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			items := make([]queryListItem, 0, len(tt.ids))
			for _, id := range tt.ids {
				items = append(items, queryListItem{SnapshotID: id})
			}

			page, marker := pageSnapshots(items, url.Values{"MaxRecords": {tt.size}}, tt.more)

			got := make([]string, 0, len(page))
			for _, item := range page {
				got = append(got, item.SnapshotID)
			}

			want := ""
			if tt.after != "" {
				want = rdsapi.PageMarker(tt.after)
			}

			if !slices.Equal(got, tt.want) || marker != want {
				t.Errorf("page = %v marker %q, want %v marker %q", got, marker, tt.want, want)
			}
		})
	}
}
