package dynamodbstreams

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/streams"
)

// AT_TIMESTAMP starts at the first record written at or after the instant. The
// SDK in the integration tests has no Timestamp member yet.
func TestGetShardIterator_AtTimestamp(t *testing.T) {
	t.Parallel()

	const arn = "arn:aws:dynamodb:us-east-1:000000000000:table/test-table/stream/2000-01-01T00:00:00.000"

	synctest.Test(t, func(t *testing.T) {
		store := streams.NewStore()
		store.RegisterStream(&streams.StreamInfo{StreamARN: arn, TableName: "test-table", StreamStatus: "ENABLED"})

		svc := New(NewMemoryStorage(store))
		ask := func(action, body string) map[string]any {
			req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
			req.Header.Set("X-Amz-Target", "DynamoDBStreams_20120810."+action)

			w := httptest.NewRecorder()
			svc.DispatchAction(w, req)

			var answered map[string]any
			if err := json.Unmarshal(w.Body.Bytes(), &answered); err != nil || w.Code != http.StatusOK {
				t.Fatalf("%s %s: status %d: %s", action, body, w.Code, w.Body)
			}

			return answered
		}

		store.PutRecord(&streams.StreamRecord{EventID: "early", StreamARN: arn})
		time.Sleep(time.Minute)

		since := time.Now().Unix()

		time.Sleep(time.Minute)
		store.PutRecord(&streams.StreamRecord{EventID: "late", StreamARN: arn})

		iterator := ask("GetShardIterator", fmt.Sprintf(`{"StreamArn":%q,"ShardId":%q,`+
			`"ShardIteratorType":"AT_TIMESTAMP","Timestamp":%d}`, arn, onlyShard(t, store, arn), since))
		records, _ := ask("GetRecords", fmt.Sprintf(`{"ShardIterator":%q}`, iterator["ShardIterator"]))["Records"].([]any)

		if len(records) != 1 {
			t.Fatalf("records = %v, want only the late one", records)
		}

		if record, _ := records[0].(map[string]any); record["eventID"] != "late" {
			t.Errorf("record = %v, want the late one", records[0])
		}
	})
}
