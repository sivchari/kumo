package batch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

// TestMain keeps the background snapshotter from writing on its own, so that
// only Close and storage.FlushSnapshots write.
func TestMain(m *testing.M) {
	if err := os.Setenv("KUMO_PERSIST_FLUSH_INTERVAL_MS", "3600000"); err != nil {
		panic(err)
	}

	os.Exit(m.Run())
}

// fixtureName names the resources of one of each kind.
const fixtureName = "saved"

// everything is what a storage answers about all it holds.
type everything struct {
	Environments []ComputeEnvironment
	Queues       []JobQueue
	Definitions  []JobDefinition
	Jobs         []Job
	Policies     []SchedulingPolicy
}

// answers returns what s holds, with the jobs that jobIDs name.
func answers(t *testing.T, s *MemoryStorage, jobIDs []string) everything {
	t.Helper()

	ctx := context.Background()

	var (
		got  everything
		errs [5]error
	)

	got.Environments, errs[0] = s.DescribeComputeEnvironments(ctx, nil)
	got.Queues, errs[1] = s.DescribeJobQueues(ctx, nil)
	got.Definitions, errs[2] = s.DescribeJobDefinitions(ctx, nil, "", "")
	got.Jobs, errs[3] = s.DescribeJobs(ctx, jobIDs)
	got.Policies, errs[4] = s.ListSchedulingPolicies(ctx)

	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}

	return got
}

// reload returns a storage of its own that holds what dir does.
func reload(t *testing.T, dir string) *MemoryStorage {
	t.Helper()

	loaded := t.TempDir()
	if err := os.CopyFS(loaded, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}

	return NewMemoryStorage(WithDataDir(loaded))
}

// Every change is in the snapshot by the next flush, without a Close: what is
// not written then is lost when kumo is killed.
func TestMemoryStorage_EveryChangeIsWritten(t *testing.T) {
	// Not parallel: FlushSnapshots writes the pending snapshots of every storage.
	ctx := context.Background()
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))

	var (
		jobIDs []string
		before everything
	)

	for _, step := range changes(ctx, s, &jobIDs) {
		if err := step.change(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}

		want := answers(t, s, jobIDs)
		if reflect.DeepEqual(want, before) {
			t.Fatalf("%s changes nothing that can be seen", step.name)
		}

		before = want

		storage.FlushSnapshots()

		if got := answers(t, reload(t, dir), jobIDs); !reflect.DeepEqual(got, want) {
			t.Errorf("after %s: saved %+v, want %+v", step.name, got, want)
		}
	}

	next, err := reload(t, dir).RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName})
	if err != nil {
		t.Fatal(err)
	}

	if next.Revision != 2 {
		t.Errorf("revision after a restart = %d, want 2", next.Revision)
	}
}

// change is one change to a storage.
type change struct {
	name   string
	change func() error
}

// changes returns a change of every kind to s, in an order in which each one
// succeeds and can be seen. The jobs it submits are appended to jobIDs.
func changes(ctx context.Context, s *MemoryStorage, jobIDs *[]string) []change {
	submit := func() error {
		job, err := s.SubmitJob(ctx, &SubmitJobInput{JobName: fixtureName, JobQueue: fixtureName, JobDefinition: fixtureName})
		if err == nil {
			*jobIDs = append(*jobIDs, job.JobID)
		}

		return err
	}
	queueARN := resourceARN(kindJobQueue, fixtureName)
	policyARN := resourceARN(kindSchedulingPolicy, fixtureName)
	reservation := int32(1)

	return []change{
		{"create compute environment", func() error {
			return second(s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: fixtureName}))
		}},
		{"create job queue", func() error {
			return second(s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: fixtureName}))
		}},
		{"register job definition", func() error {
			return second(s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName}))
		}},
		{"create scheduling policy", func() error {
			return second(s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: fixtureName}))
		}},
		{"submit job", submit},
		{"update compute environment", func() error {
			return second(s.UpdateComputeEnvironment(ctx, &UpdateComputeEnvironmentInput{ComputeEnvironment: fixtureName, State: CEStateDisabled}))
		}},
		{"update job queue", func() error {
			return second(s.UpdateJobQueue(ctx, &UpdateJobQueueInput{JobQueue: fixtureName, State: JQStateDisabled}))
		}},
		{"update scheduling policy", func() error {
			return s.UpdateSchedulingPolicy(ctx, &UpdateSchedulingPolicyInput{ARN: policyARN, FairsharePolicy: &FairsharePolicy{ComputeReservation: &reservation}})
		}},
		{"tag", func() error { return s.TagResource(ctx, queueARN, map[string]string{"k": "v"}) }},
		{"untag", func() error { return s.UntagResource(ctx, queueARN, []string{"k"}) }},
		{"deregister job definition", func() error { return s.DeregisterJobDefinition(ctx, fixtureName+":1") }},
		{"terminate job", func() error { return s.TerminateJob(ctx, (*jobIDs)[0], "done") }},
		{"submit another job", submit},
		{"delete job queue", func() error { return s.DeleteJobQueue(ctx, fixtureName) }},
		{"delete compute environment", func() error { return s.DeleteComputeEnvironment(ctx, fixtureName) }},
		{"delete scheduling policy", func() error { return s.DeleteSchedulingPolicy(ctx, policyARN) }},
	}
}

// Close writes what no flush has written yet.
func TestMemoryStorage_CloseSaves(t *testing.T) {
	// Not parallel: a flush of another test would write what Close has to.
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))

	if _, err := s.CreateJobQueue(context.Background(), &CreateJobQueueInput{JobQueueName: fixtureName}); err != nil {
		t.Fatal(err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	if got, want := answers(t, reload(t, dir), nil), answers(t, s, nil); !reflect.DeepEqual(got, want) {
		t.Errorf("saved %+v, want %+v", got, want)
	}
}

// A snapshot that does not decode leaves a service that still takes every kind
// of resource.
func TestMemoryStorage_DamagedSnapshot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	damaged := `{"computeEnvironments":null,"jobQueues":null,"jobDefinitions":null,"jobs":null,` +
		`"schedulingPolicies":null,"jobDefRevisions":"damaged"}`

	if err := os.WriteFile(filepath.Join(dir, "batch.json"), []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewMemoryStorage(WithDataDir(dir))

	for _, err := range []error{
		second(s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: fixtureName})),
		second(s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: fixtureName})),
		second(s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName})),
		second(s.SubmitJob(ctx, &SubmitJobInput{JobName: fixtureName, JobQueue: fixtureName, JobDefinition: fixtureName})),
		second(s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: fixtureName})),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A snapshot the previous version wrote loads with every member it holds, and
// its resources can be changed and deleted.
func TestMemoryStorage_EarlierSnapshot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	data, err := os.ReadFile(filepath.Join("testdata", "earlier", "batch.json"))
	if err != nil {
		t.Fatal(err)
	}

	s := reload(t, filepath.Join("testdata", "earlier"))

	const jobID = "051013d5-cd45-4eb8-9614-a4e5381c2aed"

	var saved map[string]map[string]any
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}

	got := answers(t, s, []string{jobID})

	// The orchestration and queue types are not in the snapshot: they follow from the EKS configuration.
	want := []any{
		with(saved["computeEnvironments"]["old-ce"], "containerOrchestrationType", orchestrationEKS),
		with(saved["jobQueues"]["old-jq"], "jobQueueType", orchestrationEKS),
		saved["jobDefinitions"]["old-jd:1"],
		saved["jobs"][jobID],
	}
	loaded := []any{got.Environments, got.Queues, got.Definitions, got.Jobs}

	for i, kind := range loaded {
		if decoded := decodeJSON(t, kind); !reflect.DeepEqual(decoded, []any{want[i]}) {
			t.Errorf("loaded %v, want %v", decoded, want[i])
		}
	}

	for _, err := range []error{
		second(s.UpdateJobQueue(ctx, &UpdateJobQueueInput{JobQueue: "old-jq", State: JQStateDisabled})),
		s.DeleteJobQueue(ctx, "old-jq"),
		second(s.UpdateComputeEnvironment(ctx, &UpdateComputeEnvironmentInput{ComputeEnvironment: "old-ce", State: CEStateDisabled})),
		s.DeleteComputeEnvironment(ctx, "old-ce"),
		s.TagResource(ctx, resourceARN(kindJob, jobID), map[string]string{"k": "v"}),
		s.DeregisterJobDefinition(ctx, "old-jd:1"),
		second(s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: "fair"})),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
}

// with returns the object with one more member.
func with(object any, member string, value any) any {
	members, _ := object.(map[string]any)
	members[member] = value

	return members
}

// decodeJSON returns v as the decoded form of its JSON.
func decodeJSON(t *testing.T, v any) any {
	t.Helper()

	decoded, err := deepCopy[any](v)
	if err != nil {
		t.Fatal(err)
	}

	return decoded
}

// What was returned stays as it was when the resource changes afterwards: a
// response is written after the lock is released.
func TestMemoryStorage_ReturnsCopies(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	tags := func() map[string]string { return map[string]string{"k": "v"} }
	policyARN := resourceARN(kindSchedulingPolicy, fixtureName)

	job, err := s.SubmitJob(ctx, &SubmitJobInput{JobName: fixtureName, Tags: tags()})
	if err != nil {
		t.Fatal(err)
	}

	// The order matters: each resource is returned by a create or an update.
	returned := []any{
		first(t)(s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: fixtureName, Tags: tags()})),
		first(t)(s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: fixtureName, Tags: tags()})),
		first(t)(s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName, Tags: tags()})),
		first(t)(s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: fixtureName, Tags: tags()})),
		first(t)(s.UpdateComputeEnvironment(ctx, &UpdateComputeEnvironmentInput{ComputeEnvironment: fixtureName})),
		first(t)(s.UpdateJobQueue(ctx, &UpdateJobQueueInput{JobQueue: fixtureName})),
		job,
	}
	before := []any{answers(t, s, []string{job.JobID}), returned}
	unchanged := decodeJSON(t, before)

	listed, err := s.ListTagsForResource(ctx, policyARN)
	if err != nil {
		t.Fatal(err)
	}

	for _, arn := range []string{
		resourceARN(kindComputeEnvironment, fixtureName),
		resourceARN(kindJobQueue, fixtureName),
		resourceARN(kindJobDefinition, fixtureName+":1"),
		resourceARN(kindJob, job.JobID),
		policyARN,
	} {
		if err := s.UntagResource(ctx, arn, []string{"k"}); err != nil {
			t.Fatal(err)
		}
	}

	if got := decodeJSON(t, before); !reflect.DeepEqual(got, unchanged) {
		t.Errorf("a returned value changed to %v, was %v", got, unchanged)
	}

	if !reflect.DeepEqual(listed, tags()) {
		t.Errorf("listed tags changed to %v", listed)
	}
}

// The SDK of the integration tests has no ecsSettings, and no eksConfiguration
// in UpdateComputeEnvironment, so they are tested here.
func TestMemoryStorage_EnvironmentSettings(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()

	for _, err := range []error{
		second(s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{
			ComputeEnvironmentName: fixtureName,
			EcsSettings:            document{"containerInsights": "enabled"},
			EksConfiguration:       document{eksCluster: "cluster", "kubernetesNamespace": "jobs"},
		})),
		second(s.UpdateComputeEnvironment(ctx, &UpdateComputeEnvironmentInput{
			ComputeEnvironment: fixtureName,
			EksConfiguration:   document{"accessEntry": "entry"},
		})),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	environments, err := s.DescribeComputeEnvironments(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	got := []any{environments[0].EcsSettings, environments[0].EksConfiguration}
	want := []any{
		document{"containerInsights": "enabled"},
		document{eksCluster: "cluster", "kubernetesNamespace": "jobs", "accessEntry": "entry"},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("settings = %v, want %v", got, want)
	}

	if _, err := s.UpdateComputeEnvironment(ctx, &UpdateComputeEnvironmentInput{
		ComputeEnvironment: fixtureName, EcsSettings: document{},
	}); err != nil {
		t.Fatal(err)
	}

	environments, err = s.DescribeComputeEnvironments(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(environments[0].EcsSettings) != 0 {
		t.Errorf("ecsSettings = %v after an update that empties them", environments[0].EcsSettings)
	}
}

// A scheduling policy keeps the kind it was created with. The quota share kind
// is tested here because the SDK of the integration tests has no member for it.
func TestMemoryStorage_QuotaSharePolicy(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	fifo := &QuotaSharePolicy{IdleResourceAssignmentStrategy: "FIFO"}
	arns := []string{resourceARN(kindSchedulingPolicy, "quota"), resourceARN(kindSchedulingPolicy, "fair")}

	for _, err := range []error{
		second(s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: "quota", QuotaSharePolicy: fifo})),
		second(s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: "fair", FairsharePolicy: &FairsharePolicy{}})),
		s.UpdateSchedulingPolicy(ctx, &UpdateSchedulingPolicyInput{ARN: arns[0], QuotaSharePolicy: &QuotaSharePolicy{IdleResourceAssignmentStrategy: "NONE"}}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}

	if err := s.UpdateSchedulingPolicy(ctx, &UpdateSchedulingPolicyInput{ARN: arns[0], FairsharePolicy: &FairsharePolicy{}}); err == nil {
		t.Error("a quota share policy took fair-share details")
	}

	if err := s.UpdateSchedulingPolicy(ctx, &UpdateSchedulingPolicyInput{ARN: arns[1], QuotaSharePolicy: fifo}); err == nil {
		t.Error("a fair-share policy took quota share details")
	}

	policies, err := s.DescribeSchedulingPolicies(ctx, arns)
	if err != nil {
		t.Fatal(err)
	}

	got := []any{policies[0].QuotaSharePolicy, policies[0].FairsharePolicy, policies[1].QuotaSharePolicy, policies[1].FairsharePolicy}
	want := []any{
		&QuotaSharePolicy{IdleResourceAssignmentStrategy: "NONE"}, (*FairsharePolicy)(nil),
		(*QuotaSharePolicy)(nil), &FairsharePolicy{},
	}

	if !reflect.DeepEqual(got, want) {
		t.Errorf("details = %v, want %v", got, want)
	}

	both := CreateSchedulingPolicyInput{Name: "both", FairsharePolicy: &FairsharePolicy{}, QuotaSharePolicy: fifo}
	if err := both.validate(); err == nil {
		t.Error("both kinds of details were accepted")
	}
}

// Requests that overlap neither corrupt the state, which the race detector
// watches, nor share a revision.
func TestMemoryStorage_Concurrent(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	s := NewMemoryStorage()
	submission := SubmitJobInput{JobName: fixtureName, JobQueue: fixtureName, JobDefinition: fixtureName}

	job, err := s.SubmitJob(ctx, &submission)
	if err != nil {
		t.Fatal(err)
	}

	jobARN := resourceARN(kindJob, job.JobID)
	policyARN := resourceARN(kindSchedulingPolicy, fixtureName)

	if _, err := s.CreateSchedulingPolicy(ctx, &CreateSchedulingPolicyInput{Name: fixtureName}); err != nil {
		t.Fatal(err)
	}

	var (
		wg        sync.WaitGroup
		names     = []string{"a", "b", "c", "d", "e", "f", "g", "h"}
		revisions = make([]int32, len(names))
	)

	for i, name := range names {
		calls := append(creations(ctx, s, name), reads(ctx, s, job.JobID)...)
		calls = append(calls,
			func() error {
				definition, err := s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName})
				if err == nil {
					revisions[i] = definition.Revision
				}

				return err
			},
			func() error { return second(s.SubmitJob(ctx, &submission)) },
			func() error { return s.TagResource(ctx, jobARN, map[string]string{name: "v"}) },
			func() error { return s.UntagResource(ctx, jobARN, []string{name}) },
			func() error {
				return s.UpdateSchedulingPolicy(ctx, &UpdateSchedulingPolicyInput{ARN: policyARN, FairsharePolicy: &FairsharePolicy{}})
			},
			func() error { return s.TerminateJob(ctx, job.JobID, "done") },
		)

		for _, call := range calls {
			wg.Go(func() {
				if err := call(); err != nil {
					t.Error(err)
				}
			})
		}
	}

	wg.Wait()

	slices.Sort(revisions)

	if want := []int32{1, 2, 3, 4, 5, 6, 7, 8}; !slices.Equal(revisions, want) {
		t.Errorf("revisions = %v, want %v", revisions, want)
	}
}

// creations returns the calls that create a compute environment and a job queue
// named name and then disable them.
func creations(ctx context.Context, s *MemoryStorage, name string) []func() error {
	return []func() error{
		func() error {
			_, err := s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: name})
			if err != nil {
				return err
			}

			return second(s.UpdateComputeEnvironment(ctx, &UpdateComputeEnvironmentInput{ComputeEnvironment: name, State: CEStateDisabled}))
		},
		func() error {
			_, err := s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: name})
			if err != nil {
				return err
			}

			return second(s.UpdateJobQueue(ctx, &UpdateJobQueueInput{JobQueue: name, State: JQStateDisabled}))
		},
	}
}

// reads returns a call of every operation that only reads.
func reads(ctx context.Context, s *MemoryStorage, jobID string) []func() error {
	policyARN := resourceARN(kindSchedulingPolicy, fixtureName)

	return []func() error{
		func() error { return second(s.DescribeComputeEnvironments(ctx, nil)) },
		func() error { return second(s.DescribeJobQueues(ctx, nil)) },
		func() error { return second(s.DescribeJobDefinitions(ctx, nil, "", "")) },
		func() error { return second(s.DescribeJobs(ctx, []string{jobID})) },
		func() error { return second(s.ListTagsForResource(ctx, resourceARN(kindJob, jobID))) },
		func() error { return second(s.DescribeSchedulingPolicies(ctx, []string{policyARN})) },
		func() error { return second(s.ListSchedulingPolicies(ctx)) },
	}
}

// second returns the error of a call that also returns a value.
func second[T any](_ T, err error) error {
	return err
}

// first returns what a call that must succeed returns.
func first(t *testing.T) func(any, error) any {
	t.Helper()

	return func(v any, err error) any {
		t.Helper()

		if err != nil {
			t.Fatal(err)
		}

		return v
	}
}
