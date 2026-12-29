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

	createCluster = "CreateDBCluster"
	deleteCluster = "DeleteDBCluster"
	modifyCluster = "ModifyDBCluster"

	engineMySQL   = "aurora-mysql"
	engineNeptune = "neptune"
	engineDocDB   = "docdb"

	idAurora  = "aurora"
	idNeptune = "graph"
	idDocDB   = "docs"
	idUnknown = "nope"

	describeInstances = "DescribeDBInstances"
	ambiguous         = "AmbiguousAction"

	rdsAPI     = "api/rds#1.0.0"
	neptuneAPI = "api/neptune#1.0.0"
)

// sharedCall is a request as the AWS CLI and boto3 sign it for RDS, Neptune and
// DocumentDB alike.
type sharedCall struct {
	userAgent string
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
	req.Header.Set("Authorization", "AWS4-HMAC-SHA256 Credential=test/20300101/us-east-1/rds/aws4_request")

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
			"Value": func(v string) { reply.tags = append(reply.tags, v) },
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
