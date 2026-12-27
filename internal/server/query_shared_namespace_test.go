package server

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/documentdb"
	"github.com/sivchari/kumo/internal/service/neptune"
	"github.com/sivchari/kumo/internal/service/rds"
	"github.com/sivchari/kumo/internal/service/rdsapi"
)

const clusterExists = "DBClusterAlreadyExistsFault"

// namespaceService is one of the services that name their DB instances and
// clusters in the same namespace.
type namespaceService struct {
	name   string
	api    string
	engine string
}

func namespaceServices() []namespaceService {
	return []namespaceService{
		{name: "RDS", api: rdsAPI, engine: engineMySQL},
		{name: "Neptune", api: neptuneAPI, engine: engineNeptune},
		{name: "DocumentDB", api: "api/docdb#1.0.0", engine: engineDocDB},
	}
}

func (s namespaceService) createCluster(id string) sharedCall {
	return clusterCall(createCluster, id, sharedEngine, s.engine).as(s.api)
}

func (s namespaceService) createInstance(id, cluster string) sharedCall {
	return sharedCall{userAgent: s.api, params: map[string]string{
		sharedAction:   createInstance,
		sharedInstance: id,
		sharedCluster:  cluster,
		sharedEngine:   s.engine,
		sharedClass:    "db.r5.large",
	}}
}

func (s namespaceService) renameInstance(id, newID string) sharedCall {
	return sharedCall{userAgent: s.api, params: map[string]string{
		sharedAction:              modifyInstance,
		sharedInstance:            id,
		"NewDBInstanceIdentifier": newID,
	}}
}

// namespaceStep is a call and the error code it answers with, none for success,
// and the other service its message says holds the name, if any.
type namespaceStep struct {
	name   string
	call   sharedCall
	code   string
	holder string
}

func runNamespaceSteps(t *testing.T, srv *Server, steps []namespaceStep) {
	t.Helper()

	for _, step := range steps {
		reply := step.call.send(t, srv)
		if reply.code != step.code || (step.code == "" && reply.status != http.StatusOK) {
			t.Fatalf("%s: status %d %q %s, want code %q", step.name, reply.status, reply.code, reply.message, step.code)
		}

		_, clause, _ := strings.Cut(reply.message, " (held by ")
		if got := strings.TrimSuffix(clause, ")"); got != step.holder {
			t.Fatalf("%s: message %q names %q as the holder, want %q", step.name, reply.message, got, step.holder)
		}
	}
}

// shareNames gives members one namespace, as the registered services have.
func shareNames(members ...rdsapi.NamespaceMember) {
	namespace := &rdsapi.Namespace{}
	for _, member := range members {
		namespace.Join(member)
	}
}

// An identifier one service uses for a cluster or an instance is taken for the
// other two, in any case.
func TestQueryDispatcher_SharedNamespace_TakenIdentifiers(t *testing.T) {
	t.Parallel()

	for _, holder := range namespaceServices() {
		for _, other := range namespaceServices() {
			if holder == other {
				continue
			}

			t.Run(holder.engine+" holds what "+other.engine+" asks for", func(t *testing.T) {
				t.Parallel()

				rdsStorage, neptuneStorage, docdbStorage := rds.NewMemoryStorage(), neptune.NewMemoryStorage(), documentdb.NewMemoryStorage()
				shareNames(rdsStorage, neptuneStorage, docdbStorage)
				runNamespaceSteps(t, newServerHolding(rdsStorage, neptuneStorage, docdbStorage), takenIdentifierSteps(holder, other))
			})
		}
	}
}

func takenIdentifierSteps(holder, other namespaceService) []namespaceStep {
	const (
		taken     = "shared"
		takenNode = "shared-node"
		own       = "own"
		ownNode   = "own-node"
		nodeDup   = "DBInstanceAlreadyExists"
	)

	renameCluster := func(id, newID string) sharedCall {
		return clusterCall(modifyCluster, id, "NewDBClusterIdentifier", newID).as(other.api)
	}

	return []namespaceStep{
		{name: "holder's cluster", call: holder.createCluster(taken)},
		{name: "holder's instance", call: holder.createInstance(takenNode, taken)},
		{name: "own cluster", call: other.createCluster(own)},
		{name: "own instance", call: other.createInstance(ownNode, own)},
		{name: "create cluster", call: other.createCluster("Shared"), code: clusterExists, holder: holder.name},
		{name: "rename cluster", call: renameCluster(own, "SHARED"), code: clusterExists, holder: holder.name},
		{name: "create instance", call: other.createInstance("Shared-Node", own), code: nodeDup, holder: holder.name},
		{name: "rename instance", call: other.renameInstance(ownNode, takenNode), code: nodeDup, holder: holder.name},
		{name: "create own cluster again", call: other.createCluster(own), code: clusterExists},
		{name: "create own instance again", call: other.createInstance(ownNode, own), code: nodeDup},
		{name: "a cluster's name for an instance", call: other.createInstance(taken, own)},
		{name: "rename in case only", call: renameCluster(own, "OWN")},
		{name: "rename to a free name", call: renameCluster(own, "freed")},
		{name: "delete holder's instance", call: sharedCall{userAgent: holder.api, params: map[string]string{
			sharedAction: "DeleteDBInstance", sharedInstance: takenNode, "SkipFinalSnapshot": strconv.FormatBool(true),
		}}},
		{name: "create the freed instance", call: other.createInstance(takenNode, "freed")},
	}
}

// Namesakes that versions before the shared namespace let be saved can still be
// modified.
func TestQueryDispatcher_SharedNamespace_SavedNamesakes(t *testing.T) {
	t.Parallel()

	const id = "namesake"

	rdsStorage, neptuneStorage, docdbStorage := rds.NewMemoryStorage(), neptune.NewMemoryStorage(), documentdb.NewMemoryStorage()
	srv := newServerHolding(rdsStorage, neptuneStorage, docdbStorage)
	first, second := namespaceServices()[0], namespaceServices()[1]

	runNamespaceSteps(t, srv, []namespaceStep{
		{name: "first", call: first.createCluster(id)},
		{name: "second", call: second.createCluster(id)},
	})

	shareNames(rdsStorage, neptuneStorage, docdbStorage)

	runNamespaceSteps(t, srv, []namespaceStep{
		{name: "create a namesake the service has", call: second.createCluster(id), code: clusterExists},
		{name: "modify", call: clusterCall(modifyCluster, id).as(second.api)},
		{name: "rename in case only", call: clusterCall(modifyCluster, id, "NewDBClusterIdentifier", "Namesake").as(second.api)},
	})
}

// The registered services, which New serves, share one namespace.
func TestQueryDispatcher_SharedNamespace_RegisteredServices(t *testing.T) {
	t.Parallel()

	const id = "registered-namesake"

	srv := newServerHolding(rds.NewMemoryStorage(), neptune.NewMemoryStorage(), documentdb.NewMemoryStorage())

	for _, svc := range service.Services() {
		if slices.Contains(signingIdentifiers[queryRDS], svc.Name()) {
			srv.RegisterService(svc)
		}
	}

	services := namespaceServices()
	remove := clusterCall(deleteCluster, id, "SkipFinalSnapshot", strconv.FormatBool(true)).as(services[0].api)

	t.Cleanup(func() { remove.send(t, srv) })

	runNamespaceSteps(t, srv, []namespaceStep{
		{name: "create in RDS", call: services[0].createCluster(id)},
		{name: "create in Neptune", call: services[1].createCluster(id), code: clusterExists, holder: services[0].name},
		{name: "create in DocumentDB", call: services[2].createCluster(id), code: clusterExists, holder: services[0].name},
	})
}

// Of the services asking for one identifier at once, exactly one gets it.
func TestQueryDispatcher_SharedNamespace_ConcurrentClaims(t *testing.T) {
	t.Parallel()

	rdsStorage, neptuneStorage, docdbStorage := rds.NewMemoryStorage(), neptune.NewMemoryStorage(), documentdb.NewMemoryStorage()
	shareNames(rdsStorage, neptuneStorage, docdbStorage)

	create := clusterCreators(rdsStorage, neptuneStorage, docdbStorage)
	rename := clusterRenamers(rdsStorage, neptuneStorage, docdbStorage)

	for round := range 50 {
		contested := fmt.Sprintf("contested-%d", round)
		created := countSuccesses(len(create), func(i int) bool { return create[i](t.Context(), contested) })

		if created != 1 {
			t.Fatalf("round %d: %d services created the cluster, want 1", round, created)
		}

		source := func(i int) string { return fmt.Sprintf("source-%d-%d", i, round) }

		for i := range create {
			if !create[i](t.Context(), source(i)) {
				t.Fatalf("round %d: could not create %s", round, source(i))
			}
		}

		target := fmt.Sprintf("target-%d", round)
		renamed := countSuccesses(len(rename), func(i int) bool { return rename[i](t.Context(), source(i), target) })

		if renamed != 1 {
			t.Fatalf("round %d: %d services renamed to the identifier, want 1", round, renamed)
		}
	}
}

// clusterCreators returns for each service a function that creates a cluster
// under id and reports whether it did.
func clusterCreators(rdsStorage rds.Storage, neptuneStorage neptune.Storage, docdbStorage documentdb.Storage) []func(ctx context.Context, id string) bool {
	return []func(ctx context.Context, id string) bool{
		func(ctx context.Context, id string) bool {
			_, err := rdsStorage.CreateDBCluster(ctx, &rds.CreateDBClusterInput{DBClusterIdentifier: id, Engine: engineMySQL})

			return err == nil
		},
		func(ctx context.Context, id string) bool {
			_, err := neptuneStorage.CreateDBCluster(ctx, &neptune.CreateDBClusterInput{DBClusterIdentifier: id})

			return err == nil
		},
		func(ctx context.Context, id string) bool {
			_, err := docdbStorage.CreateDBCluster(ctx, &documentdb.CreateDBClusterInput{DBClusterIdentifier: id})

			return err == nil
		},
	}
}

// clusterRenamers is clusterCreators for renaming the cluster id to newID.
func clusterRenamers(rdsStorage rds.Storage, neptuneStorage neptune.Storage, docdbStorage documentdb.Storage) []func(ctx context.Context, id, newID string) bool {
	return []func(ctx context.Context, id, newID string) bool{
		func(ctx context.Context, id, newID string) bool {
			_, err := rdsStorage.ModifyDBCluster(ctx, &rds.ModifyDBClusterInput{DBClusterIdentifier: id, NewDBClusterIdentifier: newID})

			return err == nil
		},
		func(ctx context.Context, id, newID string) bool {
			_, err := neptuneStorage.ModifyDBCluster(ctx, &neptune.ModifyDBClusterInput{DBClusterIdentifier: id, NewDBClusterIdentifier: newID})

			return err == nil
		},
		func(ctx context.Context, id, newID string) bool {
			_, err := docdbStorage.ModifyDBCluster(ctx, &documentdb.ModifyDBClusterInput{DBClusterIdentifier: id, NewDBClusterIdentifier: newID})

			return err == nil
		},
	}
}

// countSuccesses runs call for 0 to n-1 at once and counts those that report
// success.
func countSuccesses(n int, call func(i int) bool) int32 {
	var (
		wg        sync.WaitGroup
		successes atomic.Int32
	)

	for i := range n {
		wg.Go(func() {
			if call(i) {
				successes.Add(1)
			}
		})
	}

	wg.Wait()

	return successes.Load()
}
