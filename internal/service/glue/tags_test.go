package glue

import (
	"encoding/json"
	"maps"
	"net/http"
	"testing"
)

const (
	tagARNPrefix = "arn:aws:glue:us-east-1:000000000000:"
	envTag       = "env"
	testEnv      = "test"
)

// getTags returns the tags GetTags answers for the resource, or the error type.
func getTags(t *testing.T, service *Service, resource string) (map[string]string, string) {
	t.Helper()

	status, answer := call(t, service.GetTags, &GetTagsInput{ResourceArn: tagARNPrefix + resource})
	if status != http.StatusOK {
		code, _ := answer["__type"].(string)

		return nil, code
	}

	tags := map[string]string{}

	values, _ := answer["Tags"].(map[string]any)
	for key, value := range values {
		tags[key], _ = value.(string)
	}

	return tags, ""
}

// taggedResources creates a database, a table of it and a job, the database and
// the job with a tag.
func taggedResources(t *testing.T) *Service {
	t.Helper()

	service := New(NewMemoryStorage())

	for _, request := range []struct {
		handler http.HandlerFunc
		body    any
	}{
		{service.CreateDatabase, &CreateDatabaseInput{
			DatabaseInput: &DatabaseInput{Name: "db"}, Tags: map[string]string{envTag: testEnv},
		}},
		{service.CreateTable, &CreateTableInput{DatabaseName: "db", TableInput: &TableInput{Name: "t"}}},
		{service.CreateJob, &CreateJobInput{
			Name: "etl", Role: "role", Command: &JobCommand{Name: "glueetl"},
			Tags: map[string]string{"team": "data"},
		}},
	} {
		if status, answer := call(t, request.handler, request.body); status != http.StatusOK {
			t.Fatalf("create %v = %d %v", request.body, status, answer)
		}
	}

	return service
}

func TestGetTags_Resources(t *testing.T) {
	t.Parallel()

	service := taggedResources(t)

	tests := []struct {
		resource string
		want     map[string]string
		wantErr  string
	}{
		{resource: "database/db", want: map[string]string{envTag: testEnv}},
		{resource: "job/etl", want: map[string]string{"team": "data"}},
		{resource: "table/db/t", want: map[string]string{}},
		{resource: "database/none", wantErr: errEntityNotFound},
		{resource: "job/none", wantErr: errEntityNotFound},
		{resource: "table/db/none", wantErr: errEntityNotFound},
	}

	for _, test := range tests {
		t.Run(test.resource, func(t *testing.T) {
			t.Parallel()

			got, code := getTags(t, service, test.resource)
			if code != test.wantErr || !maps.Equal(got, test.want) {
				t.Errorf("GetTags(%s) = %v %q, want %v %q", test.resource, got, code, test.want, test.wantErr)
			}
		})
	}
}

func TestTagResource_NoSuchResource(t *testing.T) {
	t.Parallel()

	service := taggedResources(t)
	arn := tagARNPrefix + "database/none"

	for name, request := range map[string]struct {
		handler http.HandlerFunc
		body    any
	}{
		"TagResource":   {service.TagResource, &TagResourceInput{ResourceArn: arn, TagsToAdd: map[string]string{"a": "b"}}},
		"UntagResource": {service.UntagResource, &UntagResourceInput{ResourceArn: arn, TagsToRemove: []string{"a"}}},
	} {
		if status, answer := call(t, request.handler, request.body); answer["__type"] != errEntityNotFound {
			t.Errorf("%s = %d %v, want %s", name, status, answer, errEntityNotFound)
		}
	}
}

func TestDelete_DropsTags(t *testing.T) {
	t.Parallel()

	service := taggedResources(t)
	store, ok := service.storage.(*MemoryStorage)

	if !ok {
		t.Fatal("storage is not in memory")
	}

	createTable(t, store, "db", "u")

	for _, table := range []string{"t", "u"} {
		if status, answer := call(t, service.TagResource, &TagResourceInput{
			ResourceArn: tagARNPrefix + "table/db/" + table, TagsToAdd: map[string]string{"a": "b"},
		}); status != http.StatusOK {
			t.Fatalf("TagResource = %d %v", status, answer)
		}
	}

	// The database, the job and the two tables are tagged.
	if err := store.DeleteTable(t.Context(), "", "db", "t"); err != nil {
		t.Fatal(err)
	}

	if len(store.Tags) != 3 {
		t.Errorf("tags after a table is deleted = %v, want those of the other three", store.Tags)
	}

	if err := store.DeleteDatabase(t.Context(), "", "db"); err != nil {
		t.Fatal(err)
	}

	if err := store.DeleteJob(t.Context(), "etl"); err != nil {
		t.Fatal(err)
	}

	if len(store.Tags) != 0 {
		t.Errorf("tags after the resources are deleted = %v, want none", store.Tags)
	}
}

// A snapshot written before tags were keyed by the resource has them under the
// whole ARN.
func TestMemoryStorage_UnmarshalJSON_TagsByARN(t *testing.T) {
	t.Parallel()

	snapshot := map[string]any{
		"databases": map[string]any{"default/db": map[string]any{"name": "db"}},
		"tags": map[string]any{
			tagARNPrefix + "database/db":   map[string]string{envTag: testEnv},
			tagARNPrefix + "database/gone": map[string]string{envTag: "old"},
		},
	}

	data, err := json.Marshal(snapshot)
	if err != nil {
		t.Fatal(err)
	}

	store := NewMemoryStorage()
	if err := store.UnmarshalJSON(data); err != nil {
		t.Fatal(err)
	}

	got, code := getTags(t, New(store), "database/db")
	if want := map[string]string{envTag: testEnv}; code != "" || !maps.Equal(got, want) {
		t.Errorf("GetTags after loading = %v %q, want %v", got, code, want)
	}

	if len(store.Tags) != 1 {
		t.Errorf("tags after loading = %v, want those of the database only", store.Tags)
	}
}
