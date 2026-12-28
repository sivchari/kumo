package lambda

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// Alias names the tests create.
const (
	testAlias  = "live"
	takenAlias = "taken"
	freeAlias  = "spare"
)

// envKey is the environment variable the tests set.
const envKey = "KEY"

// publish publishes $LATEST of the test function and returns the version number.
func publish(t *testing.T, s *MemoryStorage) string {
	t.Helper()

	version, err := s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{})
	if err != nil {
		t.Fatalf("PublishVersion: %v", err)
	}

	return version.Version
}

// describeFunction changes the description of the test function.
func describeFunction(t *testing.T, s *MemoryStorage, description string) {
	t.Helper()

	req := &UpdateFunctionConfigurationRequest{Description: &description}
	if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName, req); err != nil {
		t.Fatalf("UpdateFunctionConfiguration: %v", err)
	}
}

// publishTwo publishes versions 1 and 2 of the test function, described as
// their number.
func publishTwo(t *testing.T, s *MemoryStorage) {
	t.Helper()

	for _, description := range []string{"1", "2"} {
		describeFunction(t, s, description)

		if got := publish(t, s); got != description {
			t.Fatalf("published version %s, want %s", got, description)
		}
	}
}

// createLiveAlias points testAlias at version 1 and gives version 2 the weight.
func createLiveAlias(t *testing.T, s *MemoryStorage, weight float64) {
	t.Helper()

	if _, err := s.CreateAlias(t.Context(), testFunctionName, &CreateAliasRequest{
		Name:            testAlias,
		FunctionVersion: "1",
		RoutingConfig:   &AliasRoutingConfiguration{AdditionalVersionWeights: map[string]float64{"2": weight}},
	}); err != nil {
		t.Fatalf("CreateAlias: %v", err)
	}
}

func wantErrorType(t *testing.T, err error, errType string) {
	t.Helper()

	var fnErr *FunctionError
	if !errors.As(err, &fnErr) || fnErr.Type != errType {
		t.Errorf("error = %v, want %s", err, errType)
	}
}

// updateCode is a change of the code of the test function.
func updateCode(req *UpdateFunctionCodeRequest) func(*testing.T, *MemoryStorage) {
	return func(t *testing.T, s *MemoryStorage) {
		t.Helper()

		if _, err := s.UpdateFunctionCode(t.Context(), testFunctionName, req); err != nil {
			t.Fatalf("UpdateFunctionCode: %v", err)
		}
	}
}

// A publish makes a new version only when something changed, and never reuses
// a number.
func TestPublishVersion_Numbering(t *testing.T) {
	t.Parallel()

	sameKey := updateCode(&UpdateFunctionCodeRequest{S3Key: "key"})
	tests := []struct {
		name   string
		change func(t *testing.T, s *MemoryStorage)
		want   string
	}{
		{"same values written again", func(t *testing.T, s *MemoryStorage) {
			t.Helper()
			describeFunction(t, s, "")
		}, "1"},
		{"environment changed", func(t *testing.T, s *MemoryStorage) {
			t.Helper()

			req := &UpdateFunctionConfigurationRequest{Environment: &Environment{Variables: map[string]string{envKey: "new"}}}
			if _, err := s.UpdateFunctionConfiguration(t.Context(), testFunctionName, req); err != nil {
				t.Fatalf("UpdateFunctionConfiguration: %v", err)
			}
		}, "2"},
		{"code replaced behind the same S3 key", sameKey, "2"},
		{"last version deleted", func(t *testing.T, s *MemoryStorage) {
			t.Helper()

			if err := s.DeleteVersion(t.Context(), testFunctionName, "1"); err != nil {
				t.Fatalf("DeleteVersion: %v", err)
			}
		}, "2"},
		{"function created again", func(t *testing.T, s *MemoryStorage) {
			t.Helper()

			if err := s.DeleteFunction(t.Context(), testFunctionName); err != nil {
				t.Fatalf("DeleteFunction: %v", err)
			}

			req := &CreateFunctionRequest{FunctionName: testFunctionName, Role: testRoleARN}
			if _, err := s.CreateFunction(t.Context(), req); err != nil {
				t.Fatalf("CreateFunction: %v", err)
			}
		}, "2"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName)
			sameKey(t, s)
			publish(t, s)
			tt.change(t, s)

			if got := publish(t, s); got != tt.want {
				t.Errorf("version = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestListVersionsByFunction_OrderedByNumber(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)

	want := append(make([]string, 0, 11), latestVersion)

	for i := range 10 {
		describeFunction(t, s, strconv.Itoa(i))
		want = append(want, publish(t, s))
	}

	svc := newVersionedService(t, s)
	rec := serve(t, svc.ListVersionsByFunction, http.MethodGet, testFunctionName+"/versions", "")

	var response listVersionsByFunctionResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}

	got := make([]string, 0, len(response.Versions))
	for _, version := range response.Versions {
		got = append(got, version.Version)
	}

	if !slices.Equal(got, want) {
		t.Errorf("versions = %v, want %v", got, want)
	}
}

func TestPublishVersion_Preconditions(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)

	_, err := s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{RevisionID: "stale"})
	wantErrorType(t, err, ErrPreconditionFailed)

	_, err = s.PublishVersion(t.Context(), testFunctionName, &PublishVersionRequest{CodeSha256: "wrong"})
	wantErrorType(t, err, ErrInvalidParameterValue)

	latest := getFunction(t, s, testFunctionName)

	req := &PublishVersionRequest{RevisionID: latest.RevisionID, CodeSha256: latest.CodeSha256}
	if _, err := s.PublishVersion(t.Context(), testFunctionName, req); err != nil {
		t.Errorf("PublishVersion with current values: %v", err)
	}
}

func TestCreateAlias_Refused(t *testing.T) {
	t.Parallel()

	weights := func(version string, weight float64) *AliasRoutingConfiguration {
		return &AliasRoutingConfiguration{AdditionalVersionWeights: map[string]float64{version: weight}}
	}
	tests := []struct {
		name, alias, version string
		routing              *AliasRoutingConfiguration
		errType              string
	}{
		{"digits as name", "12", "1", nil, ErrInvalidParameterValue},
		{"too long a name", strings.Repeat("a", maxAliasNameLength+1), "1", nil, ErrInvalidParameterValue},
		{"unknown version", freeAlias, "9", nil, ErrResourceNotFound},
		{"alias of an alias", freeAlias, takenAlias, nil, ErrInvalidParameterValue},
		{"unknown weighted version", freeAlias, "1", weights("9", 0.5), ErrResourceNotFound},
		{"weighted $LATEST", freeAlias, "1", weights(latestVersion, 0.5), ErrInvalidParameterValue},
		{"weighted itself", freeAlias, "1", weights("1", 0.5), ErrInvalidParameterValue},
		{"weight above one", freeAlias, "1", weights("2", 1.5), ErrInvalidParameterValue},
		{"two weights", freeAlias, "1", &AliasRoutingConfiguration{
			AdditionalVersionWeights: map[string]float64{"2": 0.1, "9": 0.1},
		}, ErrInvalidParameterValue},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			s := newTestStorageWithFunctions(t, testFunctionName)
			publishTwo(t, s)

			taken := &CreateAliasRequest{Name: takenAlias, FunctionVersion: "1"}
			if _, err := s.CreateAlias(t.Context(), testFunctionName, taken); err != nil {
				t.Fatalf("CreateAlias: %v", err)
			}

			_, err := s.CreateAlias(t.Context(), testFunctionName,
				&CreateAliasRequest{Name: tt.alias, FunctionVersion: tt.version, RoutingConfig: tt.routing})
			wantErrorType(t, err, tt.errType)
		})
	}
}
