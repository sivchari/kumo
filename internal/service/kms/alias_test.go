package kms

import (
	"encoding/json"
	"net/http"
	"testing"
	"testing/synctest"
	"time"
)

// LastUpdatedDate has a resolution of one second, so only a virtual clock can
// tell an update from the creation without waiting.
func TestUpdateAlias_MovesLastUpdatedDate(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		svc := New(NewMemoryStorage())
		keyID := createKeyViaAPI(t, svc)
		request := map[string]any{"AliasName": "alias/updated", "TargetKeyId": keyID}

		entry := func() AliasListEntry {
			t.Helper()

			var out ListAliasesResponse

			rec := callKMS(t, svc, "ListAliases", map[string]any{})
			if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || len(out.Aliases) != 1 {
				t.Fatalf("ListAliases: status %d, body %s, err %v", rec.Code, rec.Body, err)
			}

			return out.Aliases[0]
		}

		if rec := callKMS(t, svc, "CreateAlias", request); rec.Code != http.StatusOK {
			t.Fatalf("CreateAlias: status %d, body %s", rec.Code, rec.Body)
		}

		created := entry()

		time.Sleep(time.Hour)

		if rec := callKMS(t, svc, "UpdateAlias", request); rec.Code != http.StatusOK {
			t.Fatalf("UpdateAlias: status %d, body %s", rec.Code, rec.Body)
		}

		updated := entry()

		if updated.CreationDate != created.CreationDate || updated.LastUpdatedDate-created.LastUpdatedDate != time.Hour.Seconds() {
			t.Errorf("dates after update = %v / %v, want creation %v and an update one hour later", updated.CreationDate, updated.LastUpdatedDate, created.CreationDate)
		}
	})
}
