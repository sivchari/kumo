package eks

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sivchari/kumo/internal/storage"
)

// answer returns v as a client would receive it, or the error of the call.
func answer(v any, err error) string {
	if err != nil {
		return err.Error()
	}

	data, err := json.Marshal(v)
	if err != nil {
		return err.Error()
	}

	return string(data)
}

func TestMemoryStorage_Restart(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	s := NewMemoryStorage(WithDataDir(dir))

	// check restarts after each change, as a server killed without Close would.
	check := func(change string) {
		t.Helper()
		storage.FlushSnapshots()

		restarted := NewMemoryStorage(WithDataDir(dir))

		want := answer(s.DescribeCluster(ctx, "c"))
		if got := answer(restarted.DescribeCluster(ctx, "c")); got != want {
			t.Errorf("after %s, cluster = %s, want %s", change, got, want)
		}

		want = answer(s.DescribeNodegroup(ctx, "c", "n"))
		if got := answer(restarted.DescribeNodegroup(ctx, "c", "n")); got != want {
			t.Errorf("after %s, node group = %s, want %s", change, got, want)
		}
	}

	if _, err := s.CreateCluster(ctx, &CreateClusterRequest{Name: "c", Tags: map[string]string{"a": "b"}}); err != nil {
		t.Fatal(err)
	}

	check("CreateCluster")

	if _, err := s.CreateNodegroup(ctx, &CreateNodegroupRequest{ClusterName: "c", NodegroupName: "n"}); err != nil {
		t.Fatal(err)
	}

	check("CreateNodegroup")

	if _, err := s.DeleteNodegroup(ctx, "c", "n"); err != nil {
		t.Fatal(err)
	}

	check("DeleteNodegroup")

	if _, err := s.DeleteCluster(ctx, "c"); err != nil {
		t.Fatal(err)
	}

	check("DeleteCluster")

	// Close writes at once what is only scheduled to be written.
	last := &CreateClusterRequest{Name: "last", ClientRequestToken: "token"}
	if _, err := s.CreateCluster(ctx, last); err != nil {
		t.Fatal(err)
	}

	if err := New(s).Close(); err != nil {
		t.Fatal(err)
	}

	// A create retried across the restart is still known as a retry.
	if _, err := NewMemoryStorage(WithDataDir(dir)).CreateCluster(ctx, last); err != nil {
		t.Errorf("retried after Close: %v", err)
	}
}

// What the storage answers is encoded after its lock is released, while other
// requests change the resource.
func TestMemoryStorage_AnswersAreCopies(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	s := NewMemoryStorage()

	createdCluster, createErr := s.CreateCluster(ctx, &CreateClusterRequest{Name: "c"})
	createdNodegroup, nodegroupErr := s.CreateNodegroup(ctx, &CreateNodegroupRequest{ClusterName: "c", NodegroupName: "n"})
	cluster, describeErr := s.DescribeCluster(ctx, "c")
	nodegroup, describeNodegroupErr := s.DescribeNodegroup(ctx, "c", "n")

	if err := errors.Join(createErr, nodegroupErr, describeErr, describeNodegroupErr); err != nil {
		t.Fatal(err)
	}

	answers := []any{createdCluster, createdNodegroup, cluster, nodegroup}
	want := answer(answers, nil)

	var (
		wg  sync.WaitGroup
		got string
	)

	// Nothing orders the two, so the race detector reports a shared value.
	wg.Go(func() { got = answer(answers, nil) })
	wg.Go(func() {
		_, nodegroupErr := s.DeleteNodegroup(ctx, "c", "n")
		_, clusterErr := s.DeleteCluster(ctx, "c")

		if err := errors.Join(nodegroupErr, clusterErr); err != nil {
			t.Error(err)
		}
	})
	wg.Wait()

	if after := answer(answers, nil); got != want || after != want {
		t.Errorf("answers changed with the resources:\n%s\nwant\n%s", after, want)
	}
}

func TestNewMemoryStorage_ServerRegion(t *testing.T) {
	t.Setenv("AWS_DEFAULT_REGION", "eu-west-1")

	cluster, err := NewMemoryStorage().CreateCluster(t.Context(), &CreateClusterRequest{Name: "c"})
	if err != nil {
		t.Fatal(err)
	}

	if !strings.HasPrefix(cluster.Arn, "arn:aws:eks:eu-west-1:") {
		t.Errorf("ARN = %q, want the region of the server", cluster.Arn)
	}
}

func TestMemoryStorage_OverlappingCreates(t *testing.T) {
	t.Parallel()

	const requests = 8

	var (
		wg      sync.WaitGroup
		created atomic.Int32
	)

	ctx := t.Context()
	s := NewMemoryStorage()

	for range requests {
		wg.Go(func() {
			_, err := s.CreateCluster(ctx, &CreateClusterRequest{Name: "c"})

			var apiErr *Error

			switch {
			case err == nil:
				created.Add(1)
			case !errors.As(err, &apiErr) || apiErr.Code != errResourceInUse:
				t.Error(err)
			}
		})
	}

	wg.Wait()

	if got := created.Load(); got != 1 {
		t.Errorf("%d requests created the cluster, want 1", got)
	}

	for i := range requests {
		wg.Go(func() {
			req := &CreateNodegroupRequest{ClusterName: "c", NodegroupName: fmt.Sprintf("n%d", i)}
			if _, err := s.CreateNodegroup(ctx, req); err != nil {
				t.Error(err)
			}
		})
	}

	wg.Wait()

	if names, _, err := s.ListNodegroups(ctx, "c", maxPageSize, ""); err != nil || len(names) != requests {
		t.Errorf("node groups = %v, %v, want %d", names, err, requests)
	}
}
