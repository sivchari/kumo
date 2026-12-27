package glue

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// call sends body to the handler and returns the status and the answer.
func call(t *testing.T, handler http.HandlerFunc, body any) (int, map[string]any) {
	t.Helper()

	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	handler(recorder, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(string(data))))

	answer := map[string]any{}
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		t.Fatalf("unmarshal %q: %v", recorder.Body.String(), err)
	}

	return recorder.Code, answer
}

// matchingTables returns the tables of the database that expression selects, read
// one table per page.
func matchingTables(t *testing.T, service *Service, expression string) []string {
	t.Helper()

	names := []string{}
	token := any("")
	size := int32(1)

	for token != nil && len(names) < 10 {
		next, _ := token.(string)

		status, answer := call(t, service.GetTables, &GetTablesInput{
			DatabaseName: "db", Expression: expression, MaxResults: &size, NextToken: next,
		})
		if status != http.StatusOK {
			t.Fatalf("GetTables(%q) = %d %v", expression, status, answer)
		}

		tables, _ := answer["TableList"].([]any)
		for _, table := range tables {
			fields, _ := table.(map[string]any)
			name, _ := fields["Name"].(string)
			names = append(names, name)
		}

		token = answer["NextToken"]
	}

	return names
}

func TestGetTables_Expression(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	if err := store.CreateDatabase(t.Context(), "", &DatabaseInput{Name: "db"}); err != nil {
		t.Fatal(err)
	}

	const (
		old, plain, dated = "old_orders", "orders", "orders_2025"
		others, one, two  = "users", "v1", "v12"
	)

	for _, name := range []string{plain, dated, old, others, one, two} {
		createTable(t, store, "db", name)
	}

	service := New(store)

	tests := []struct {
		expression string
		want       []string
	}{
		{"", []string{old, plain, dated, others, one, two}},
		{"orders", []string{plain}},
		{"ORDERS", []string{plain}},
		{"orders*", []string{plain, dated}},
		{"*orders", []string{old, plain}},
		{"*order*", []string{old, plain, dated}},
		{"users|v1", []string{others, one}},
		{"orders.*", []string{plain, dated}},
		{"v[0-9]*", []string{one, two}},
		{`v\d*`, []string{one, two}},
		{"nothing", []string{}},
	}

	for _, test := range tests {
		t.Run(test.expression, func(t *testing.T) {
			t.Parallel()

			if got := matchingTables(t, service, test.expression); !slices.Equal(got, test.want) {
				t.Errorf("tables matching %q = %q, want %q", test.expression, got, test.want)
			}
		})
	}
}

func TestGetTables_RefusesExpression(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	if err := store.CreateDatabase(t.Context(), "", &DatabaseInput{Name: "db"}); err != nil {
		t.Fatal(err)
	}

	createTable(t, store, "db", "a")
	createTable(t, store, "db", "b")

	service := New(store)
	size := int32(1)
	_, first := call(t, service.GetTables, &GetTablesInput{DatabaseName: "db", Expression: "*", MaxResults: &size})
	token, _ := first["NextToken"].(string)

	tests := []struct {
		name string
		body *GetTablesInput
	}{
		{"not a regular expression", &GetTablesInput{DatabaseName: "db", Expression: "("}},
		{"token of another expression", &GetTablesInput{DatabaseName: "db", NextToken: token}},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			status, answer := call(t, service.GetTables, test.body)
			if status != http.StatusBadRequest || answer["__type"] != errInvalidInput {
				t.Errorf("GetTables(%+v) = %d %v, want 400 %s", test.body, status, answer, errInvalidInput)
			}
		})
	}
}
