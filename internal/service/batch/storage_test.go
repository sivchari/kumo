package batch

import (
	"context"
	"os"
	"path/filepath"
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

// state is what a storage answers about one of each resource.
type state struct {
	environments int
	queues       int
	jobStatus    string
	// revision is that of the next registration of the fixture's definition.
	revision int32
}

// fixtureName names the resources of one of each kind.
const fixtureName = "saved"

// readState loads dir into a storage of its own and reports what it holds.
func readState(t *testing.T, dir, jobID string) state {
	t.Helper()

	ctx := context.Background()
	// The revision is read by registering, which must not write back to dir.
	loaded := t.TempDir()

	if err := os.CopyFS(loaded, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}

	s := NewMemoryStorage(WithDataDir(loaded))

	environments, err := s.DescribeComputeEnvironments(ctx, []string{fixtureName})
	if err != nil {
		t.Fatal(err)
	}

	queues, err := s.DescribeJobQueues(ctx, []string{fixtureName})
	if err != nil {
		t.Fatal(err)
	}

	jobs, err := s.DescribeJobs(ctx, []string{jobID})
	if err != nil {
		t.Fatal(err)
	}

	definition, err := s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName, Type: JobDefTypeContainer})
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	got := state{environments: len(environments), queues: len(queues), revision: definition.Revision}
	if len(jobs) == 1 {
		got.jobStatus = jobs[0].Status
	}

	return got
}

// Every change is in the snapshot by the next flush, without a Close: what is
// not written then is lost when kumo is killed.
func TestMemoryStorage_EveryChangeIsWritten(t *testing.T) {
	// Not parallel: FlushSnapshots writes the pending snapshots of every storage.
	ctx := context.Background()
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))

	var jobID string

	steps := []struct {
		name   string
		change func() error
		want   state
	}{
		{"create compute environment", func() error {
			_, err := s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: fixtureName, Type: CETypeUnmanaged})

			return err
		}, state{environments: 1, revision: 1}},
		{"create job queue", func() error {
			_, err := s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: fixtureName})

			return err
		}, state{environments: 1, queues: 1, revision: 1}},
		{"register job definition", func() error {
			_, err := s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName, Type: JobDefTypeContainer})

			return err
		}, state{environments: 1, queues: 1, revision: 2}},
		{"submit job", func() error {
			job, err := s.SubmitJob(ctx, &SubmitJobInput{JobName: fixtureName, JobQueue: fixtureName, JobDefinition: fixtureName})
			if err == nil {
				jobID = job.JobID
			}

			return err
		}, state{environments: 1, queues: 1, revision: 2, jobStatus: JobStatusSubmitted}},
		{"terminate job", func() error {
			return s.TerminateJob(ctx, jobID, "done")
		}, state{environments: 1, queues: 1, revision: 2, jobStatus: JobStatusFailed}},
		{"delete job queue", func() error {
			return s.DeleteJobQueue(ctx, fixtureName)
		}, state{environments: 1, revision: 2, jobStatus: JobStatusFailed}},
		{"delete compute environment", func() error {
			return s.DeleteComputeEnvironment(ctx, fixtureName)
		}, state{revision: 2, jobStatus: JobStatusFailed}},
	}

	for _, step := range steps {
		if err := step.change(); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}

		storage.FlushSnapshots()

		if got := readState(t, dir, jobID); got != step.want {
			t.Errorf("after %s: saved %+v, want %+v", step.name, got, step.want)
		}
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

	if got, want := readState(t, dir, ""), (state{queues: 1, revision: 1}); got != want {
		t.Errorf("saved %+v, want %+v", got, want)
	}
}

// A snapshot that does not decode leaves an empty service that still takes
// every kind of resource.
func TestMemoryStorage_DamagedSnapshot(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dir := t.TempDir()
	damaged := `{"computeEnvironments":{},"jobQueues":{},"jobDefinitions":{},"jobs":{},"jobDefRevisions":"damaged"}`

	if err := os.WriteFile(filepath.Join(dir, "batch.json"), []byte(damaged), 0o600); err != nil {
		t.Fatal(err)
	}

	s := NewMemoryStorage(WithDataDir(dir))

	if _, err := s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: fixtureName}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: fixtureName}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName, Type: JobDefTypeContainer}); err != nil {
		t.Fatal(err)
	}

	if _, err := s.SubmitJob(ctx, &SubmitJobInput{JobName: fixtureName, JobQueue: fixtureName, JobDefinition: fixtureName}); err != nil {
		t.Fatal(err)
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

	var (
		wg        sync.WaitGroup
		names     = []string{"a", "b", "c", "d", "e", "f", "g", "h"}
		revisions = make([]int32, len(names))
	)

	// overlapping returns the requests one caller makes.
	overlapping := func(i int) []func() error {
		return []func() error{
			func() error {
				definition, err := s.RegisterJobDefinition(ctx, &RegisterJobDefinitionInput{JobDefinitionName: fixtureName, Type: JobDefTypeContainer})
				if err == nil {
					revisions[i] = definition.Revision
				}

				return err
			},
			func() error { return second(s.SubmitJob(ctx, &submission)) },
			func() error {
				return second(s.CreateComputeEnvironment(ctx, &CreateComputeEnvironmentInput{ComputeEnvironmentName: names[i]}))
			},
			func() error { return second(s.CreateJobQueue(ctx, &CreateJobQueueInput{JobQueueName: names[i]})) },
			func() error { return second(s.DescribeComputeEnvironments(ctx, nil)) },
			func() error { return second(s.DescribeJobQueues(ctx, nil)) },
			func() error { return second(s.DescribeJobs(ctx, []string{job.JobID})) },
			func() error { return s.TerminateJob(ctx, job.JobID, "done") },
		}
	}

	for i := range names {
		for _, call := range overlapping(i) {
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

// second returns the error of a call that also returns a value.
func second[T any](_ T, err error) error {
	return err
}
