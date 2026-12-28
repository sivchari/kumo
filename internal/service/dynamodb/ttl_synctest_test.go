package dynamodb

import (
	"context"
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

const (
	ttlTestTable = "ttl-test"
	ttlTestAttr  = "expires_at"
	ttlTestPK    = "pk"

	// ttlReaperInterval is how often the reaper runs.
	ttlReaperInterval = 30 * time.Second
)

// TTL deletes the items whose time has passed, and only while it is enabled.
func TestTTLReaper_DeletesExpiredItems(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		ctx := context.Background()
		// Without a data directory no snapshot ticker outlives the bubble.
		store := NewMemoryStorage("")
		defer func() { _ = store.Close() }()

		_, err := store.CreateTable(ctx, &CreateTableRequest{
			TableName:            ttlTestTable,
			KeySchema:            []KeySchemaElement{{AttributeName: ttlTestPK, KeyType: keyTypeHash}},
			AttributeDefinitions: []AttributeDefinition{{AttributeName: ttlTestPK, AttributeType: "S"}},
		})
		if err != nil {
			t.Fatal(err)
		}

		if err := store.UpdateTimeToLive(ctx, ttlTestTable, ttlTestAttr, true); err != nil {
			t.Fatal(err)
		}

		put := func(pk string, expiresIn time.Duration) {
			t.Helper()

			expiresAt := strconv.FormatInt(time.Now().Add(expiresIn).Unix(), 10)
			item := Item{ttlTestPK: {S: new(pk)}, ttlTestAttr: {N: &expiresAt}}

			if _, err := store.PutItem(ctx, ttlTestTable, item, false, ConditionInput{}); err != nil {
				t.Fatal(err)
			}
		}
		assertStored := func(pk string, want bool) {
			t.Helper()

			time.Sleep(ttlReaperInterval)
			synctest.Wait()

			item, err := store.GetItem(ctx, ttlTestTable, Item{ttlTestPK: {S: new(pk)}})
			if err != nil || (item != nil) != want {
				t.Errorf("item %q = %v, %v, want stored: %v", pk, item, err, want)
			}
		}

		put("expired", -time.Second)
		put("alive", time.Hour)
		assertStored("expired", false)
		assertStored("alive", true)

		if err := store.UpdateTimeToLive(ctx, ttlTestTable, ttlTestAttr, false); err != nil {
			t.Fatal(err)
		}

		put("expired after disabling", -time.Second)
		assertStored("expired after disabling", true)

		if _, enabled, err := store.DescribeTimeToLive(ctx, ttlTestTable); err != nil || enabled {
			t.Errorf("DescribeTimeToLive() = enabled %v, %v, want disabled", enabled, err)
		}
	})
}
