package kinesis

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/fxamacker/cbor/v2"
)

// cborCall sends a request as the AWS SDK for Java does, in CBOR, and returns
// the status and the members of the response.
func cborCall(t *testing.T, svc *Service, action string, request map[string]any) (int, map[string]cbor.RawMessage) {
	t.Helper()

	body, err := cbor.Marshal(request)
	if err != nil {
		t.Fatalf("%s: encode: %v", action, err)
	}

	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", bytes.NewReader(body))
	req.Header.Set("X-Amz-Target", svc.TargetPrefix()+"."+action)
	req.Header.Set("Content-Type", "application/x-amz-cbor-1.1")

	rec := httptest.NewRecorder()
	svc.DispatchAction(rec, req)

	if got := rec.Header().Get("Content-Type"); got != "application/x-amz-cbor-1.1" {
		t.Fatalf("%s: Content-Type %q, status %d, body %q", action, got, rec.Code, rec.Body.String())
	}

	var members map[string]cbor.RawMessage
	if err := cbor.Unmarshal(rec.Body.Bytes(), &members); err != nil {
		t.Fatalf("%s: decode %x: %v", action, rec.Body.Bytes(), err)
	}

	return rec.Code, members
}

func cborValue[T any](t *testing.T, data cbor.RawMessage) T {
	t.Helper()

	var value T
	if err := cbor.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode %x: %v", []byte(data), err)
	}

	return value
}

// cborMillis reads a timestamp the way the AWS SDK for Java does: a whole number
// of milliseconds, behind the tag of an epoch time.
func cborMillis(t *testing.T, data cbor.RawMessage) int64 {
	t.Helper()

	tag := cborValue[cbor.RawTag](t, data)
	if tag.Number != 1 {
		t.Fatalf("tag %d, want 1", tag.Number)
	}

	return cborValue[int64](t, tag.Content)
}

const streamNameMember = "StreamName"

// TestDispatchAction_CBOR checks that requests and responses in CBOR carry
// blobs as byte strings and timestamps as milliseconds.
func TestDispatchAction_CBOR(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())
	before := time.Now().UnixMilli()
	data := []byte{0, 1, 0xff}

	call := func(action string, request map[string]any) map[string]cbor.RawMessage {
		t.Helper()

		status, members := cborCall(t, svc, action, request)
		if status != http.StatusOK {
			t.Fatalf("%s: status %d: %s", action, status, cborValue[string](t, members["message"]))
		}

		return members
	}

	call("CreateStream", map[string]any{streamNameMember: testStreamName, "ShardCount": 1})
	call("PutRecord", map[string]any{streamNameMember: testStreamName, "Data": data, "PartitionKey": "pk"})
	call("PutRecords", map[string]any{
		streamNameMember: testStreamName,
		"Records":        []any{map[string]any{"Data": data, "PartitionKey": "pk"}},
	})

	iterator := cborValue[string](t, call("GetShardIterator", map[string]any{
		streamNameMember: testStreamName, "ShardId": testShardID,
		"ShardIteratorType": ShardIteratorTypeAtTimestamp,
		"Timestamp":         cbor.Tag{Number: 1, Content: before},
	})["ShardIterator"])

	page := call("GetRecords", map[string]any{"ShardIterator": iterator, "Limit": 10})
	records := cborValue[[]map[string]cbor.RawMessage](t, page["Records"])

	if len(records) != 2 {
		t.Fatalf("%d records, want 2", len(records))
	}

	if got := cborValue[any](t, records[0]["Data"]); !bytes.Equal(asBytes(got), data) {
		t.Errorf("Data is %#v, want the byte string %x", got, data)
	}

	summary := cborValue[map[string]cbor.RawMessage](t, call("DescribeStreamSummary",
		map[string]any{streamNameMember: testStreamName})["StreamDescriptionSummary"])

	for name, value := range map[string]cbor.RawMessage{
		"ApproximateArrivalTimestamp": records[0]["ApproximateArrivalTimestamp"],
		"StreamCreationTimestamp":     summary["StreamCreationTimestamp"],
	} {
		if got := cborMillis(t, value); got < before || got > time.Now().UnixMilli() {
			t.Errorf("%s = %d, want the milliseconds of now", name, got)
		}
	}
}

func asBytes(value any) []byte {
	data, _ := value.([]byte)

	return data
}

// TestDispatchAction_CBORErrors checks that errors of a CBOR request are in CBOR
// and name their type.
func TestDispatchAction_CBORErrors(t *testing.T) {
	t.Parallel()

	svc := New(NewMemoryStorage())

	tests := []struct {
		action  string
		request map[string]any
		code    string
	}{
		{"DescribeStreamSummary", map[string]any{streamNameMember: "absent"}, errResourceNotFound},
		{"GetRecords", map[string]any{"ShardIterator": "forged"}, errInvalidArgument},
		{"NoSuchAction", map[string]any{}, "InvalidAction"},
	}
	for _, tt := range tests {
		t.Run(tt.action, func(t *testing.T) {
			t.Parallel()

			status, members := cborCall(t, svc, tt.action, tt.request)
			if code := cborValue[string](t, members["__type"]); status != http.StatusBadRequest || code != tt.code {
				t.Errorf("status %d, __type %s, want 400 %s", status, code, tt.code)
			}
		})
	}
}
