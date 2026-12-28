package lambda

import "testing"

const (
	testFunctionName = "my-fn"
	testRoleARN      = "arn:aws:iam::000000000000:role/test-role"
)

// newTestStorageWithFunctions returns a storage in ap-northeast-1 holding
// the named functions.
func newTestStorageWithFunctions(t *testing.T, names ...string) *MemoryStorage {
	t.Helper()

	s := NewMemoryStorage("http://localhost:4566")
	s.region = "ap-northeast-1"

	for _, name := range names {
		if _, err := s.CreateFunction(t.Context(), &CreateFunctionRequest{
			FunctionName: name,
			Role:         testRoleARN,
		}); err != nil {
			t.Fatalf("CreateFunction(%q): %v", name, err)
		}
	}

	return s
}
