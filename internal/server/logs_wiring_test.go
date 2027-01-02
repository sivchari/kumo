package server

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sivchari/kumo/internal/service"
	"github.com/sivchari/kumo/internal/service/cloudwatchlogs"
	"github.com/sivchari/kumo/internal/service/firehose"
)

// No API of Firehose reads records back, so the delivery to it is checked here.
func TestWireLogsFilters_Firehose(t *testing.T) {
	t.Parallel()

	records := firehose.NewMemoryStorage()

	stream, err := records.CreateDeliveryStream(t.Context(), &firehose.CreateDeliveryStreamInput{DeliveryStreamName: "logs"})
	if err != nil {
		t.Fatal(err)
	}

	logs := cloudwatchlogs.New(cloudwatchlogs.NewMemoryStorage(""), "")
	registry := service.NewRegistry()
	registry.Register(logs)
	registry.Register(firehose.New(records))
	wireLogsFilters(registry)

	call := func(action, body string) {
		t.Helper()

		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(body))
		r.Header.Set("X-Amz-Target", "Logs_20140328."+action)

		w := httptest.NewRecorder()
		logs.DispatchAction(w, r)

		if w.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", action, w.Code, w.Body)
		}
	}

	call("CreateLogGroup", `{"logGroupName":"g"}`)
	call("CreateLogStream", `{"logGroupName":"g","logStreamName":"s"}`)
	call("PutSubscriptionFilter", `{"logGroupName":"g","filterName":"f","filterPattern":"","destinationArn":"`+stream.DeliveryStreamARN+`"}`)
	call("PutLogEvents", `{"logGroupName":"g","logStreamName":"s","logEvents":[{"message":"kept","timestamp":`+
		strconv.FormatInt(time.Now().UnixMilli(), 10)+`}]}`)

	delivered := records.Streams["logs"].Records
	if len(delivered) != 1 {
		t.Fatalf("the delivery stream has %d records, want 1", len(delivered))
	}

	reader, err := gzip.NewReader(bytes.NewReader(delivered[0].Data))
	if err != nil {
		t.Fatalf("the record is not gzip: %v", err)
	}

	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{`"logGroup":"g"`, `"subscriptionFilters":["f"]`, `"message":"kept"`} {
		if !strings.Contains(string(data), want) {
			t.Errorf("the record %s lacks %s", data, want)
		}
	}
}
