package ssm

import (
	"testing"
	"time"
)

type fixedPublicParameters map[string]string

func (f fixedPublicParameters) PublicParameter(name string) (string, time.Time, bool) {
	value, ok := f[name]

	return value, time.Time{}, ok
}

// A data directory may hold a parameter under a public name, so it must keep
// answering after a restart.
func TestGetParameter_StoredBeforeRestartWinsOverPublic(t *testing.T) {
	t.Parallel()

	const name = "/aws/service/example/ami"

	dir := t.TempDir()
	first := NewMemoryStorage(WithDataDir(dir))

	stored := &PutParameterRequest{Name: name, Value: "ami-stored", Type: ParameterTypeString}
	if _, err := first.PutParameter(t.Context(), stored); err != nil {
		t.Fatal(err)
	}

	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second := NewMemoryStorage(WithDataDir(dir))

	t.Cleanup(func() {
		if err := second.Close(); err != nil {
			t.Errorf("close: %v", err)
		}
	})

	second.SetPublicParameters(fixedPublicParameters{name: "ami-public"})

	assertValue := func(want string) {
		t.Helper()

		got, err := second.GetParameter(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}

		if got.Value != want {
			t.Errorf("GetParameter value = %q, want %q", got.Value, want)
		}

		many, invalid, err := second.GetParameters(t.Context(), []string{name})
		if err != nil {
			t.Fatal(err)
		}

		if len(many) != 1 || many[0].Value != want || len(invalid) != 0 {
			t.Errorf("GetParameters = %v, invalid %v, want one value %q", many, invalid, want)
		}
	}

	assertValue("ami-stored")

	if err := second.DeleteParameter(t.Context(), name); err != nil {
		t.Fatal(err)
	}

	assertValue("ami-public")
}
