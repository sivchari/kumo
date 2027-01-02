//go:build integration

package terraform_test

import (
	"cmp"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
)

// waitingFile, in fixturesDir, names the fixtures that spend most of their time
// in the provider's waiters, each with about how many seconds it takes in CI.
// The numbers only order them.
const waitingFile = "waiting.json"

// waitingPerSlot is how many slots waiting fixtures get for each -parallel
// slot. Waiting costs little CPU, but each fixture keeps a CLI and its
// providers in memory.
const waitingPerSlot = 2

// readWaiting reads waitingFile. A name that is not among fixtures fails the
// test, so that a renamed fixture does not lose its place unnoticed.
func readWaiting(t *testing.T, fixtures []string) map[string]int {
	t.Helper()

	raw, err := os.ReadFile(filepath.Join(fixturesDir, waitingFile))
	if err != nil {
		t.Fatalf("read %s: %v", waitingFile, err)
	}

	var waiting map[string]int
	if err := json.Unmarshal(raw, &waiting); err != nil {
		t.Fatalf("parse %s: %v", waitingFile, err)
	}

	for name := range waiting {
		if !slices.Contains(fixtures, name) {
			t.Fatalf("%s names %q, which is no fixture", waitingFile, name)
		}
	}

	return waiting
}

// parallelSlots returns the value of -parallel.
func parallelSlots(t *testing.T) int {
	t.Helper()

	slots, err := strconv.Atoi(flag.Lookup("test.parallel").Value.String())
	if err != nil {
		t.Fatalf("read -parallel: %v", err)
	}

	return slots
}

// runScheduled runs run for every fixture in a subtest of t named after it, and
// returns when all have finished. Of the fixtures that are not in waiting,
// slots run at a time. Those in waiting start longest first in waitingPerSlot
// further slots for each of these, and also take these once no other fixture is
// left.
//
// t.Parallel does not do this: it holds a slot for as long as a fixture waits,
// and starts subtests in no set order.
func runScheduled(t *testing.T, fixtures []string, waiting map[string]int, slots int, run func(*testing.T, string)) {
	t.Helper()

	longestFirst := slices.Clone(fixtures)
	slices.SortStableFunc(longestFirst, func(a, b string) int { return cmp.Compare(waiting[b], waiting[a]) })

	busyQueue := make(chan string, len(fixtures))
	waitingQueue := make(chan string, len(fixtures))

	for _, name := range longestFirst {
		if _, ok := waiting[name]; ok {
			waitingQueue <- name
		} else {
			busyQueue <- name
		}
	}

	close(busyQueue)
	close(waitingQueue)

	var wg sync.WaitGroup

	startSlot := func(queues ...<-chan string) {
		wg.Go(func() {
			for _, queue := range queues {
				for name := range queue {
					t.Run(name, func(t *testing.T) { run(t, name) })
				}
			}
		})
	}

	for range slots {
		startSlot(busyQueue, waitingQueue)

		for range waitingPerSlot {
			startSlot(waitingQueue)
		}
	}

	wg.Wait()
}

func TestRunScheduled(t *testing.T) {
	t.Parallel()

	// w1 to w3 wait, w3 the longest.
	fixtures := []string{"b1", "b2", "w1", "w2", "w3"}
	waiting := map[string]int{"w1": 1, "w2": 2, "w3": 3}

	started := make(chan string)
	release := make(chan struct{})
	order := make(chan []string, 1)

	go func() {
		var names []string

		for name := range started {
			names = append(names, name)

			// One slot comes with two for waiting fixtures. Nothing ends
			// before all three are taken.
			if len(names) == 3 {
				close(release)
			}
		}

		order <- names
	}()

	runScheduled(t, fixtures, waiting, 1, func(_ *testing.T, name string) {
		started <- name

		<-release
	})
	close(started)

	got := <-order

	first := slices.Sorted(slices.Values(got[:3]))
	if want := []string{"b1", "w2", "w3"}; !slices.Equal(first, want) {
		t.Errorf("fixtures running at first = %v, want %v", first, want)
	}

	if all := slices.Sorted(slices.Values(got)); !slices.Equal(all, fixtures) {
		t.Errorf("fixtures run = %v, want each of %v once", all, fixtures)
	}
}
