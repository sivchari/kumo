package lambda

import (
	"slices"
	"testing"
)

// urlARNs returns the ARNs of the function URLs a key covers, in order.
func urlARNs(t *testing.T, s *MemoryStorage, key string) []string {
	t.Helper()

	configs, err := s.ListFunctionURLConfigs(t.Context(), key)
	if err != nil {
		t.Fatalf("ListFunctionURLConfigs(%q): %v", key, err)
	}

	arns := make([]string, 0, len(configs))
	for _, cfg := range configs {
		arns = append(arns, cfg.FunctionArn)
	}

	slices.Sort(arns)

	return arns
}

func TestFunctionURL_Alias(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0.5)

	spec := FunctionURLConfigSpec{AuthType: authTypeNone}
	aliasKey := testFunctionName + ":" + testAlias

	for _, key := range []string{testFunctionName, aliasKey} {
		if _, err := s.CreateFunctionURLConfig(t.Context(), key, spec); err != nil {
			t.Fatalf("CreateFunctionURLConfig(%q): %v", key, err)
		}
	}

	_, err := s.CreateFunctionURLConfig(t.Context(), testFunctionName+":ghost", spec)
	wantErrorType(t, err, ErrResourceNotFound)

	latest, err := s.GetFunction(t.Context(), testFunctionName)
	if err != nil {
		t.Fatalf("GetFunction: %v", err)
	}

	aliasARN := latest.FunctionArn + ":" + testAlias

	if got, want := urlARNs(t, s, testFunctionName), []string{latest.FunctionArn, aliasARN}; !slices.Equal(got, want) {
		t.Errorf("URLs of the function = %v, want %v", got, want)
	}

	if got, want := urlARNs(t, s, aliasKey), []string{aliasARN}; !slices.Equal(got, want) {
		t.Errorf("URLs of the alias = %v, want %v", got, want)
	}

	if err := s.DeleteAlias(t.Context(), testFunctionName, testAlias); err != nil {
		t.Fatalf("DeleteAlias: %v", err)
	}

	if got, want := urlARNs(t, s, testFunctionName), []string{latest.FunctionArn}; !slices.Equal(got, want) {
		t.Errorf("URLs after DeleteAlias = %v, want %v", got, want)
	}

	if len(s.FunctionURLs) != 1 {
		t.Errorf("stored URLs = %d, want 1", len(s.FunctionURLs))
	}
}

func TestDeleteFunction_RemovesPublications(t *testing.T) {
	t.Parallel()

	s := newTestStorageWithFunctions(t, testFunctionName)
	publishTwo(t, s)
	createLiveAlias(t, s, 0.5)

	spec := FunctionURLConfigSpec{AuthType: authTypeNone}
	if _, err := s.CreateFunctionURLConfig(t.Context(), testFunctionName+":"+testAlias, spec); err != nil {
		t.Fatalf("CreateFunctionURLConfig: %v", err)
	}

	if err := s.DeleteFunction(t.Context(), testFunctionName); err != nil {
		t.Fatalf("DeleteFunction: %v", err)
	}

	if len(s.FunctionURLs) != 0 {
		t.Errorf("stored URLs = %d, want 0", len(s.FunctionURLs))
	}

	if rel := s.Releases[testFunctionName]; rel.LastVersion != 2 || rel.Versions != nil || rel.Aliases != nil {
		t.Errorf("releases = %+v, want only the last version number", rel)
	}
}
