package server

import (
	"encoding/xml"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/documentdb"
	"github.com/sivchari/kumo/internal/service/neptune"
	"github.com/sivchari/kumo/internal/service/rds"
)

const (
	sharedAction   = "Action"
	sharedEngine   = "Engine"
	sharedCluster  = "DBClusterIdentifier"
	sharedInstance = "DBInstanceIdentifier"
	sharedClass    = "DBInstanceClass"
	modifyInstance = "ModifyDBInstance"
	createInstance = "CreateDBInstance"

	createCluster    = "CreateDBCluster"
	deleteCluster    = "DeleteDBCluster"
	describeClusters = "DescribeDBClusters"
	modifyCluster    = "ModifyDBCluster"

	engineMySQL   = "aurora-mysql"
	engineNeptune = "neptune"
	engineDocDB   = "docdb"

	idAurora   = "aurora"
	idNeptune  = "graph"
	idDocDB    = "docs"
	idInstance = "node"
	idUnknown  = "nope"

	describeInstances = "DescribeDBInstances"
	clusterNotFound   = "DBClusterNotFoundFault"
	ambiguous         = "AmbiguousAction"

	rdsAPI     = "api/rds#1.0.0"
	neptuneAPI = "api/neptune#1.0.0"

	auroraARN  = "arn:aws:rds:us-east-1:000000000000:cluster:aurora"
	neptuneARN = "arn:aws:rds:us-east-1:000000000000:cluster:graph"
	docdbARN   = "arn:aws:rds:us-east-1:000000000000:cluster:docs"
)

// sharedCall is a request as the AWS CLI and boto3 sign it for RDS, Neptune and
// DocumentDB alike.
type sharedCall struct {
	userAgent string
	unsigned  bool
	params    map[string]string
}

// sharedReply is the part of a Query response the tests look at.
type sharedReply struct {
	status    int
	code      string
	message   string
	arns      []string
	instances []string
	tags      []string
	classes   []string
	snapshots []string
	marker    string
}

func newRDSFamilyServer(t *testing.T) *Server {
	t.Helper()

	return newServerHolding(rds.NewMemoryStorage(), neptune.NewMemoryStorage(), documentdb.NewMemoryStorage())
}

// newServerHolding returns a server of RDS, Neptune and DocumentDB on the given
// storages. It leaves their names unshared, so that a test can set up the
// namesakes that data saved by earlier versions holds; shareNames shares them.
func newServerHolding(rdsStorage rds.Storage, neptuneStorage neptune.Storage, docdbStorage documentdb.Storage) *Server {
	logger := slog.New(slog.DiscardHandler)
	srv := &Server{
		registry:        service.NewRegistry(),
		router:          NewRouter(logger),
		jsonDispatcher:  NewJSONProtocolDispatcher(),
		queryDispatcher: NewQueryProtocolDispatcher(),
		cborDispatcher:  NewCBORProtocolDispatcher(),
		logger:          logger,
	}

	srv.RegisterService(rds.New(rdsStorage))
	srv.RegisterService(neptune.New(neptuneStorage))
	srv.RegisterService(documentdb.New(docdbStorage))

	return srv
}

func (c sharedCall) send(t *testing.T, srv *Server) sharedReply {
	t.Helper()

	form := url.Values{"Version": {"2014-10-31"}}
	for key, value := range c.params {
		form.Set(key, value)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", c.userAgent)

	if !c.unsigned {
		req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential=test/20300101/us-east-1/rds/aws4_request")
	}

	rec := httptest.NewRecorder()
	srv.unifiedDispatcher(rec, req)

	return decodeSharedReply(t, rec)
}

// decodeSharedReply collects the error and the ARNs from any response of the
// three services.
func decodeSharedReply(t *testing.T, rec *httptest.ResponseRecorder) sharedReply {
	t.Helper()

	reply := sharedReply{status: rec.Code}
	decoder := xml.NewDecoder(rec.Body)

	for {
		token, err := decoder.Token()
		if err != nil {
			break
		}

		start, ok := token.(xml.StartElement)
		if !ok {
			continue
		}

		fields := map[string]func(string){
			"Code":         func(v string) { reply.code = v },
			"Message":      func(v string) { reply.message = v },
			"DBClusterArn": func(v string) { reply.arns = append(reply.arns, v) },
			"DBInstanceArn": func(v string) {
				reply.instances = append(reply.instances, v)
			},
			"Value":     func(v string) { reply.tags = append(reply.tags, v) },
			sharedClass: func(v string) { reply.classes = append(reply.classes, v) },
			"DBClusterSnapshotIdentifier": func(v string) {
				reply.snapshots = append(reply.snapshots, v)
			},
			"Marker": func(v string) { reply.marker = v },
		}

		set, ok := fields[start.Name.Local]
		if !ok {
			continue
		}

		var value string
		if err := decoder.DecodeElement(&value, &start); err != nil {
			t.Fatalf("decode %s: %v", start.Name.Local, err)
		}

		set(value)
	}

	slices.Sort(reply.arns)
	slices.Sort(reply.instances)

	return reply
}

func clusterCall(action, id string, more ...string) sharedCall {
	params := map[string]string{sharedAction: action}
	if id != "" {
		params[sharedCluster] = id
	}

	for i := 0; i+1 < len(more); i += 2 {
		params[more[i]] = more[i+1]
	}

	return sharedCall{params: params}
}

func (c sharedCall) as(userAgent string) sharedCall {
	c.userAgent = userAgent

	return c
}

// createClusters creates one cluster for each of the three services, naming
// none of them.
func createClusters(t *testing.T, srv *Server) {
	t.Helper()

	for id, engine := range map[string]string{idAurora: engineMySQL, idNeptune: engineNeptune, idDocDB: engineDocDB} {
		reply := clusterCall(createCluster, id, sharedEngine, engine).send(t, srv)
		if reply.status != http.StatusOK {
			t.Fatalf("create %s: status %d %s: %s", id, reply.status, reply.code, reply.message)
		}
	}
}

func TestQueryDispatcher_SharedSigningName_CreateByEngine(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, engine, want string }{
		{name: idAurora, engine: engineMySQL, want: auroraARN},
		{name: idNeptune, engine: engineNeptune, want: neptuneARN},
		{name: idDocDB, engine: engineDocDB, want: docdbARN},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reply := clusterCall(createCluster, tt.name, sharedEngine, tt.engine).send(t, newRDSFamilyServer(t))
			if !slices.Equal(reply.arns, []string{tt.want}) {
				t.Errorf("status %d %s %s, ARNs %v, want %s", reply.status, reply.code, reply.message, reply.arns, tt.want)
			}
		})
	}
}

func TestQueryDispatcher_SharedSigningName_DescribeClusters(t *testing.T) {
	t.Parallel()

	all := []string{docdbARN, neptuneARN, auroraARN}
	filter := func(values ...string) sharedCall {
		params := make([]string, 0, 2+2*len(values))
		params = append(params, "Filters.Filter.1.Name", engineFilterName)

		for i, value := range values {
			params = append(params, "Filters.Filter.1.Values.Value."+string(rune('1'+i)), value)
		}

		return clusterCall(describeClusters, "", params...)
	}

	tests := []struct {
		name   string
		call   sharedCall
		status int
		code   string
		want   []string
	}{
		{name: "list answers for all three", call: clusterCall(describeClusters, ""), status: http.StatusOK, want: all},
		{
			name: "list by the CLI answers for all three", status: http.StatusOK, want: all,
			call: clusterCall(describeClusters, "").as("aws-cli/2.44.8 md/command#neptune.describe-db-clusters"),
		},
		{name: "engine filter", call: filter(engineNeptune), status: http.StatusOK, want: []string{neptuneARN}},
		{name: "engine filter of two", call: filter(engineDocDB, engineMySQL), status: http.StatusOK, want: []string{docdbARN, auroraARN}},
		{name: "engine filter without a match", call: filter("postgres"), status: http.StatusOK},
		{name: "neptune by identifier", call: clusterCall(describeClusters, idNeptune), status: http.StatusOK, want: []string{neptuneARN}},
		{
			name: "identifier outweighs the CLI command", status: http.StatusOK, want: []string{docdbARN},
			call: clusterCall(describeClusters, idDocDB).as("aws-cli/2.44.8 md/command#rds.describe-db-clusters"),
		},
		{name: "unknown identifier", call: clusterCall(describeClusters, "nope"), status: http.StatusNotFound, code: clusterNotFound},
	}

	srv := newRDSFamilyServer(t)
	createClusters(t, srv)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			reply := tt.call.send(t, srv)
			want := slices.Sorted(slices.Values(tt.want))

			if reply.status != tt.status || reply.code != tt.code || !slices.Equal(reply.arns, want) {
				t.Errorf("status %d code %q ARNs %v, want %d %q %v", reply.status, reply.code, reply.arns, tt.status, tt.code, want)
			}
		})
	}
}

// RDS, Neptune and DocumentDB all have DescribeGlobalClusters, so their empty
// lists are combined for a request naming none, and an unknown identifier is
// reported.
func TestQueryDispatcher_SharedSigningName_DescribeGlobalClusters(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)

	for identifier, want := range map[string]string{"": "", idUnknown: "GlobalClusterNotFoundFault"} {
		call := sharedCall{params: map[string]string{sharedAction: "DescribeGlobalClusters", "GlobalClusterIdentifier": identifier}}
		if reply := call.send(t, srv); reply.code != want {
			t.Errorf("identifier %q: status %d code %q %s, want code %q", identifier, reply.status, reply.code, reply.message, want)
		}
	}
}

// Modify and delete reach the service holding the resource, whatever the
// request says besides.
func TestQueryDispatcher_SharedSigningName_ExistingCluster(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name, action, id, want, code string
	}{
		{name: "modify docdb", action: modifyCluster, id: idDocDB, want: docdbARN},
		{name: "modify aurora", action: modifyCluster, id: idAurora, want: auroraARN},
		{name: "modify neptune", action: modifyCluster, id: idNeptune, want: neptuneARN},
		{name: "modify unknown", action: modifyCluster, id: idUnknown, code: clusterNotFound},
		{name: "delete neptune", action: deleteCluster, id: idNeptune, want: neptuneARN},
		{name: "delete docdb", action: deleteCluster, id: idDocDB, want: docdbARN},
		{name: "delete unknown", action: deleteCluster, id: idUnknown, code: clusterNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newRDSFamilyServer(t)
			createClusters(t, srv)

			call := clusterCall(tt.action, tt.id)
			if tt.action == deleteCluster {
				// AWS refuses a delete that says nothing about the final snapshot.
				call = clusterCall(tt.action, tt.id, "SkipFinalSnapshot", "true")
			}

			reply := call.send(t, srv)

			var want []string
			if tt.want != "" {
				want = []string{tt.want}
			}

			if reply.code != tt.code || !slices.Equal(reply.arns, want) {
				t.Errorf("status %d code %q ARNs %v, want code %q ARNs %v", reply.status, reply.code, reply.arns, tt.code, want)
			}
		})
	}
}

// A new instance goes where its cluster is, or else where its engine says.
func TestQueryDispatcher_SharedSigningName_Instances(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)
	createClusters(t, srv)

	const instanceARN = "arn:aws:rds:us-east-1:000000000000:db:node"

	steps := []struct {
		name   string
		params []string
		want   []string
	}{
		{name: "create", params: []string{sharedAction, createInstance, sharedInstance, idInstance, sharedCluster, idNeptune, sharedEngine, engineNeptune, sharedClass, "db.r5.large"}, want: []string{instanceARN}},
		{name: "describe", params: []string{sharedAction, describeInstances, sharedInstance, idInstance}, want: []string{instanceARN}},
		{name: "list", params: []string{sharedAction, describeInstances}, want: []string{instanceARN}},
		{name: "modify", params: []string{sharedAction, modifyInstance, sharedInstance, idInstance, sharedClass, "db.r5.xlarge"}, want: []string{instanceARN}},
		{name: "delete", params: []string{sharedAction, "DeleteDBInstance", sharedInstance, idInstance}, want: []string{instanceARN}},
		{name: "list after delete", params: []string{sharedAction, describeInstances}},
	}

	for _, step := range steps {
		call := sharedCall{params: map[string]string{}}
		for i := 0; i+1 < len(step.params); i += 2 {
			call.params[step.params[i]] = step.params[i+1]
		}

		reply := call.send(t, srv)
		if reply.status != http.StatusOK || !slices.Equal(reply.instances, step.want) {
			t.Fatalf("%s: status %d %s %s, ARNs %v, want %v", step.name, reply.status, reply.code, reply.message, reply.instances, step.want)
		}
	}
}

// A request with filters names no resource, so it reaches all three services,
// each of which keeps only what passes.
func TestQueryDispatcher_SharedSigningName_Filters(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)
	createClusters(t, srv)

	for id, engine := range map[string]string{idAurora: engineMySQL, idNeptune: engineNeptune, idDocDB: engineDocDB} {
		create := clusterCall(createInstance, id, sharedInstance, id+"-node", sharedClass, "db.r5.large", sharedEngine, engine)
		if reply := create.send(t, srv); reply.status != http.StatusOK {
			t.Fatalf("create instance of %s: status %d %s %s", id, reply.status, reply.code, reply.message)
		}
	}

	filtered := func(name, value string) sharedReply {
		return clusterCall(describeInstances, "",
			"Filters.Filter.1.Name", name, "Filters.Filter.1.Values.Value.1", value).send(t, srv)
	}

	for _, id := range []string{idAurora, idNeptune, idDocDB} {
		want := []string{"arn:aws:rds:us-east-1:000000000000:db:" + id + "-node"}
		if reply := filtered("db-cluster-id", id); !slices.Equal(reply.instances, want) {
			t.Errorf("db-cluster-id %s: status %d %s, ARNs %v, want %v", id, reply.status, reply.message, reply.instances, want)
		}
	}

	if reply := filtered("dbi-resource-id", "db-MISSING"); reply.status != http.StatusOK || len(reply.instances) != 0 {
		t.Errorf("unknown dbi-resource-id: status %d %s, ARNs %v, want none", reply.status, reply.message, reply.instances)
	}

	if reply := filtered("no-such-filter", "x"); reply.code != "InvalidParameterValue" {
		t.Errorf("unknown filter: status %d code %q, want InvalidParameterValue", reply.status, reply.code)
	}
}

// tagCall is a call on the tags of the resource arn names.
func tagCall(action, arn string, more ...string) sharedCall {
	return clusterCall(action, "", append([]string{resourceNameParam, arn}, more...)...)
}

// A call on tags reaches the service holding the resource it names, whether the
// request names a service or not.
func TestQueryDispatcher_SharedSigningName_Tags(t *testing.T) {
	t.Parallel()

	tests := []struct{ name, userAgent string }{
		{name: "unnamed"},
		{name: queryRDS, userAgent: rdsAPI},
		{name: queryNeptune, userAgent: neptuneAPI},
		{name: queryDocumentDB, userAgent: "api/docdb#1.0.0"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			srv := newRDSFamilyServer(t)
			createClusters(t, srv)

			for _, arn := range []string{auroraARN, neptuneARN, docdbARN} {
				steps := []struct {
					call sharedCall
					want []string
				}{
					{call: tagCall("AddTagsToResource", arn, "Tags.Tag.1.Key", "env", "Tags.Tag.1.Value", arn)},
					{call: tagCall("ListTagsForResource", arn), want: []string{arn}},
					{call: tagCall("RemoveTagsFromResource", arn, "TagKeys.member.1", "env")},
					{call: tagCall("ListTagsForResource", arn)},
				}

				for _, step := range steps {
					reply := step.call.as(tt.userAgent).send(t, srv)
					if reply.status != http.StatusOK || !slices.Equal(reply.tags, step.want) {
						t.Fatalf("%s %s: status %d %s %s, tags %v, want %v",
							step.call.params[sharedAction], arn, reply.status, reply.code, reply.message, reply.tags, step.want)
					}
				}
			}
		})
	}
}

// Two resources with one ARN can only come from requests naming two services.
// A signed call on its tags that names none is ambiguous, and one that is not
// even signed goes to RDS.
func TestQueryDispatcher_SharedSigningName_TagNamesakes(t *testing.T) {
	t.Parallel()

	const twinARN = "arn:aws:rds:us-east-1:000000000000:cluster:twin"

	for _, unsigned := range []bool{false, true} {
		srv := newRDSFamilyServer(t)

		for _, api := range []string{rdsAPI, neptuneAPI} {
			if reply := clusterCall(createCluster, "twin", sharedEngine, engineNeptune).as(api).send(t, srv); reply.status != http.StatusOK {
				t.Fatalf("create with %s: status %d %s", api, reply.status, reply.message)
			}
		}

		add := tagCall("AddTagsToResource", twinARN, "Tags.Tag.1.Key", "env", "Tags.Tag.1.Value", "rds")
		add.unsigned = unsigned

		wantCode, wantTags := ambiguous, []string(nil)
		if unsigned {
			wantCode, wantTags = "", []string{"rds"}
		}

		if reply := add.send(t, srv); reply.code != wantCode {
			t.Fatalf("add, unsigned %t: status %d code %q %s, want code %q", unsigned, reply.status, reply.code, reply.message, wantCode)
		}

		for api, want := range map[string][]string{rdsAPI: wantTags, neptuneAPI: nil} {
			reply := tagCall("ListTagsForResource", twinARN).as(api).send(t, srv)
			if !slices.Equal(reply.tags, want) {
				t.Errorf("list with %s, unsigned %t: tags %v, want %v", api, unsigned, reply.tags, want)
			}
		}
	}
}

// A signed ModifyDBInstance that names no service does not guess which of two
// instances of one name is meant. One that is not even signed goes to RDS, whose
// action it was before Neptune and DocumentDB had it.
func TestQueryDispatcher_SharedSigningName_InstanceNamesakes(t *testing.T) {
	t.Parallel()

	const (
		small = "db.r5.large"
		large = "db.r5.xlarge"
	)

	for _, unsigned := range []bool{false, true} {
		srv := newRDSFamilyServer(t)

		for _, api := range []string{rdsAPI, neptuneAPI} {
			create := sharedCall{userAgent: api, params: map[string]string{
				sharedAction: createInstance, sharedInstance: idInstance, sharedClass: small, sharedEngine: engineNeptune,
			}}
			if reply := create.send(t, srv); reply.status != http.StatusOK {
				t.Fatalf("create with %s: status %d %s", api, reply.status, reply.message)
			}
		}

		modify := sharedCall{unsigned: unsigned, params: map[string]string{
			sharedAction: modifyInstance, sharedInstance: idInstance, sharedClass: large,
		}}
		wantCode, wantClass := ambiguous, small

		if unsigned {
			wantCode, wantClass = "", large
		}

		if reply := modify.send(t, srv); reply.code != wantCode {
			t.Fatalf("modify, unsigned %t: status %d code %q %s, want code %q", unsigned, reply.status, reply.code, reply.message, wantCode)
		}

		for api, want := range map[string]string{rdsAPI: wantClass, neptuneAPI: small} {
			describe := sharedCall{userAgent: api, params: map[string]string{sharedAction: describeInstances, sharedInstance: idInstance}}
			if reply := describe.send(t, srv); !slices.Equal(reply.classes, []string{want}) {
				t.Errorf("describe with %s, unsigned %t: classes %v, want %s", api, unsigned, reply.classes, want)
			}
		}
	}
}

// Only requests naming a service can give two services the same identifier, and
// nothing in a request naming none says which of the two it means.
func TestQueryDispatcher_SharedSigningName_Namesakes(t *testing.T) {
	t.Parallel()

	srv := newRDSFamilyServer(t)

	for _, api := range []string{"api/rds#1.0.0", "api/neptune#1.0.0"} {
		if reply := clusterCall(createCluster, "twin", sharedEngine, engineNeptune).as(api).send(t, srv); reply.status != http.StatusOK {
			t.Fatalf("create with %s: status %d %s", api, reply.status, reply.message)
		}
	}

	if reply := clusterCall(describeClusters, "twin").send(t, srv); reply.code != "AmbiguousAction" {
		t.Errorf("status %d code %q ARNs %v, want AmbiguousAction", reply.status, reply.code, reply.arns)
	}
}
