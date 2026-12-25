package rdsapi

import "fmt"

// paramFinalSnapshot is the parameter that names the final snapshot of a delete.
const paramFinalSnapshot = "FinalDBSnapshotIdentifier"

// DeleteOption says more about how a DB instance or cluster is deleted.
type DeleteOption func(*FinalSnapshot)

// FinalSnapshot is what a delete asks about the final snapshot.
type FinalSnapshot struct {
	Skip       bool
	Identifier string
}

// WithFinalSnapshot takes a final snapshot named identifier before the delete.
// An empty identifier names none.
func WithFinalSnapshot(identifier string) DeleteOption {
	return func(f *FinalSnapshot) {
		f.Identifier = identifier
	}
}

// WithSkipFinalSnapshot deletes without a final snapshot if skip is true.
func WithSkipFinalSnapshot(skip bool) DeleteOption {
	return func(f *FinalSnapshot) {
		f.Skip = skip
	}
}

// NewFinalSnapshot returns what opts ask for.
func NewFinalSnapshot(opts ...DeleteOption) *FinalSnapshot {
	f := &FinalSnapshot{}
	for _, o := range opts {
		o(f)
	}

	return f
}

// NewDeleteFinalSnapshot is NewFinalSnapshot for a delete that also takes skip
// as an argument, which opts override.
func NewDeleteFinalSnapshot(skip bool, opts ...DeleteOption) *FinalSnapshot {
	return NewFinalSnapshot(append([]DeleteOption{WithSkipFinalSnapshot(skip)}, opts...)...)
}

// Check returns the error AWS answers a delete with that neither skips the final
// snapshot nor names it, does both, or gives it a name no snapshot can have.
func (f *FinalSnapshot) Check() error {
	switch {
	case f.Skip && f.Identifier != "":
		return codedError(codeInvalidParameterCombination,
			"FinalDBSnapshotIdentifier can not be specified when SkipFinalSnapshot is enabled.")
	case !f.Skip && f.Identifier == "":
		return codedError(codeInvalidParameterCombination,
			"FinalDBSnapshotIdentifier is required unless SkipFinalSnapshot is specified.")
	}

	if err := CheckSnapshotIdentifier(paramFinalSnapshot, f.Identifier); err != nil {
		return fmt.Errorf("failed to check the final snapshot identifier: %w", err)
	}

	return nil
}

// CheckClusterInstance is Check for the delete of an instance in a DB cluster.
// The cluster holds its data, so it has no final DB snapshot: it needs neither
// parameter and cannot name one.
func (f *FinalSnapshot) CheckClusterInstance() error {
	if f.Identifier != "" {
		return codedError(codeInvalidParameterCombination,
			"FinalDBSnapshotIdentifier can not be specified when deleting a cluster instance")
	}

	return nil
}
