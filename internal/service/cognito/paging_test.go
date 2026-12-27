package cognito

import (
	"encoding/json"
	"fmt"
	"testing"
)

// TestListOperations_DefaultPageSize checks that a list without a limit answers
// 60 items and the token of the rest. ListUserPools has no default: MaxResults
// is required.
func TestListOperations_DefaultPageSize(t *testing.T) {
	t.Parallel()

	store := NewMemoryStorage()
	svc := New(store)
	poolID := createPagedResources(t, store, defaultPageSize+1)

	for _, tt := range []struct {
		name, action, limit, field, tokenField string
		want                                   int
	}{
		{name: "clients", action: "ListUserPoolClients", field: "UserPoolClients", tokenField: "NextToken", want: 60},
		{name: "users", action: "ListUsers", field: "Users", tokenField: "PaginationToken", want: 60},
		{name: "users with limit 0", action: "ListUsers", limit: `,"Limit":0`, field: "Users", tokenField: "PaginationToken", want: 60},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			rec := dispatchCognitoAction(t, svc, tt.action, `{"UserPoolId":"`+poolID+`"`+tt.limit+`}`)

			var resp map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
				t.Fatal(err)
			}

			items, ok := resp[tt.field].([]any)
			if !ok {
				t.Fatalf("no %s in %s", tt.field, rec.Body)
			}

			if len(items) != tt.want {
				t.Errorf("got %d items, want %d", len(items), tt.want)
			}

			if token, _ := resp[tt.tokenField].(string); token == "" {
				t.Errorf("got no %s", tt.tokenField)
			}
		})
	}
}

// createPagedResources creates a user pool with count clients and count users,
// and returns its ID.
func createPagedResources(t *testing.T, storage Storage, count int) string {
	t.Helper()

	pool, err := storage.CreateUserPool(t.Context(), &CreateUserPoolRequest{Region: asupRegion, PoolName: "paging"})
	if err != nil {
		t.Fatal(err)
	}

	for i := range count {
		if _, err := storage.CreateUserPoolClient(t.Context(), &CreateUserPoolClientRequest{
			UserPoolID: pool.ID, ClientName: fmt.Sprintf("client-%d", i),
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := storage.AdminCreateUser(t.Context(), &AdminCreateUserRequest{
			UserPoolID: pool.ID, Username: fmt.Sprintf("user-%d", i),
		}); err != nil {
			t.Fatal(err)
		}
	}

	return pool.ID
}
