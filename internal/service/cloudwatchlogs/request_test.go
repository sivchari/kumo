package cloudwatchlogs

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateGroupNameFilter_PrefixAndPattern(t *testing.T) {
	t.Parallel()

	long := strings.Repeat("a", maxGroupFilterLength+1)

	tests := []struct {
		name            string
		prefix, pattern string
		wantErr         bool
	}{
		{name: "no filter"},
		{name: "prefix", prefix: "/aws/lambda/"},
		{name: "pattern", pattern: "a.b-c_d/#"},
		{name: "prefix and pattern", prefix: "a", pattern: "a", wantErr: true},
		{name: "long prefix", prefix: long, wantErr: true},
		{name: "long pattern", pattern: long, wantErr: true},
		{name: "pattern with a wildcard", pattern: "a*", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateGroupNameFilter(tt.prefix, tt.pattern); (err != nil) != tt.wantErr {
				t.Errorf("validateGroupNameFilter() = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestValidateStreamOrder_OrderByAndPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name            string
		orderBy, prefix string
		wantErr         bool
	}{
		{name: "default with a prefix", prefix: "a"},
		{name: "by name with a prefix", orderBy: orderByLogStreamName, prefix: "a"},
		{name: "by event time", orderBy: orderByLastEventTime},
		{name: "by event time with a prefix", orderBy: orderByLastEventTime, prefix: "a", wantErr: true},
		{name: "unknown", orderBy: "CreationTime", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateStreamOrder(tt.orderBy, tt.prefix); (err != nil) != tt.wantErr {
				t.Errorf("validateStreamOrder() = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestDescribePageSize_Range(t *testing.T) {
	t.Parallel()

	limit := func(v int32) *int32 { return &v }

	tests := []struct {
		name    string
		limit   *int32
		want    int
		wantErr bool
	}{
		{name: "absent", want: 50},
		{name: "smallest", limit: limit(1), want: 1},
		{name: "largest", limit: limit(50), want: 50},
		{name: "zero", limit: limit(0), wantErr: true},
		{name: "too large", limit: limit(51), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := describePageSize(tt.limit)
			if (err != nil) != tt.wantErr || got != tt.want {
				t.Errorf("describePageSize() = %d, %v, want %d, wantErr %t", got, err, tt.want, tt.wantErr)
			}
		})
	}
}

func TestValidateTimeRange_Bounds(t *testing.T) {
	t.Parallel()

	zero, negative := int64(0), int64(-1)

	tests := []struct {
		name       string
		start, end *int64
		wantErr    bool
	}{
		{name: "absent"},
		{name: "epoch", start: &zero, end: &zero},
		{name: "negative start", start: &negative, wantErr: true},
		{name: "negative end", end: &negative, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateTimeRange(tt.start, tt.end); (err != nil) != tt.wantErr {
				t.Errorf("validateTimeRange() = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestReadCompressibleRequest_DecompressedSize(t *testing.T) {
	t.Parallel()

	const prefix, suffix = `{"logGroupName":"`, `"}`

	for size, wantErr := range map[int]bool{maxDecompressedBytes: false, maxDecompressedBytes + 1: true} {
		var compressed bytes.Buffer

		zw := gzip.NewWriter(&compressed)
		if _, err := zw.Write([]byte(prefix + strings.Repeat("a", size-len(prefix)-len(suffix)) + suffix)); err != nil {
			t.Fatalf("failed to compress: %v", err)
		}

		if err := zw.Close(); err != nil {
			t.Fatalf("failed to compress: %v", err)
		}

		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", &compressed)
		r.Header.Set("Content-Encoding", encodingGzip)

		var req PutLogEventsRequest
		if err := readCompressibleRequest(r, &req); (err != nil) != wantErr {
			t.Errorf("readCompressibleRequest() of %d bytes = %v, wantErr %t", size, err, wantErr)
		}
	}
}

func TestValidateStreamSelection_NamesAndPrefix(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		names   []string
		prefix  string
		wantErr bool
	}{
		{name: "neither"},
		{name: "prefix", prefix: "a"},
		{name: "names", names: make([]string, maxFilterStreams)},
		{name: "both", names: []string{"a"}, prefix: "a", wantErr: true},
		{name: "empty list", names: []string{}, wantErr: true},
		{name: "too many", names: make([]string, maxFilterStreams+1), wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if err := validateStreamSelection(tt.names, tt.prefix); (err != nil) != tt.wantErr {
				t.Errorf("validateStreamSelection() = %v, wantErr %t", err, tt.wantErr)
			}
		})
	}
}

func TestRequestedLogGroup_NameOrIdentifier(t *testing.T) {
	t.Parallel()

	const (
		name = "/aws/lambda/fn"
		arn  = "arn:aws:logs:us-east-1:000000000000:log-group:" + name
	)

	tests := []struct {
		caseName   string
		name       string
		identifier string
		wantErr    bool
	}{
		{caseName: "name", name: name},
		{caseName: "name as identifier", identifier: name},
		{caseName: "ARN", identifier: arn},
		{caseName: "ARN with a wildcard", identifier: arn + ":*"},
		{caseName: "both", name: name, identifier: arn, wantErr: true},
		{caseName: "neither", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.caseName, func(t *testing.T) {
			t.Parallel()

			got, err := requestedLogGroup(tt.name, tt.identifier)
			if (err != nil) != tt.wantErr {
				t.Fatalf("requestedLogGroup() error = %v, wantErr %t", err, tt.wantErr)
			}

			if !tt.wantErr && got != name {
				t.Errorf("requestedLogGroup() = %q, want %q", got, name)
			}
		})
	}
}

func TestReadCompressibleRequest_Body(t *testing.T) {
	t.Parallel()

	const body = `{"logGroupName":"g"}`

	var compressed bytes.Buffer

	zw := gzip.NewWriter(&compressed)
	if _, err := zw.Write([]byte(body)); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	if err := zw.Close(); err != nil {
		t.Fatalf("failed to compress: %v", err)
	}

	tests := []struct {
		name     string
		encoding string
		body     string
		wantErr  bool
	}{
		{name: "plain", body: body},
		{name: "compressed", encoding: encodingGzip, body: compressed.String()},
		{name: "not compressed despite the header", encoding: encodingGzip, body: body, wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/", strings.NewReader(tt.body))
			if tt.encoding != "" {
				r.Header.Set("Content-Encoding", tt.encoding)
			}

			var req PutLogEventsRequest

			err := readCompressibleRequest(r, &req)
			if (err != nil) != tt.wantErr {
				t.Fatalf("readCompressibleRequest() error = %v, wantErr %t", err, tt.wantErr)
			}

			if !tt.wantErr && req.LogGroupName != "g" {
				t.Errorf("LogGroupName = %q, want %q", req.LogGroupName, "g")
			}
		})
	}
}
