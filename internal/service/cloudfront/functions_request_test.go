package cloudfront

import (
	"encoding/base64"
	"encoding/xml"
	"errors"
	"strings"
	"testing"
)

func TestFunctionSourceFromXML_Config(t *testing.T) {
	t.Parallel()

	code := base64.StdEncoding.EncodeToString([]byte("function handler(e) { return e.request; }"))

	config := func(comment, rest string) string {
		return "<FunctionConfig><Comment>" + comment + "</Comment><Runtime>cloudfront-js-2.0</Runtime>" + rest + "</FunctionConfig>"
	}

	cases := map[string]struct {
		config  string
		wantErr string
	}{
		"no FunctionConfig":   {config: "", wantErr: "FunctionConfig is required."},
		"no Comment":          {config: "<FunctionConfig><Runtime>cloudfront-js-2.0</Runtime></FunctionConfig>", wantErr: "FunctionConfig.Comment is required."},
		"no Runtime":          {config: "<FunctionConfig><Comment>c</Comment></FunctionConfig>", wantErr: "FunctionConfig.Runtime is required."},
		"empty Runtime":       {config: "<FunctionConfig><Comment>c</Comment><Runtime></Runtime></FunctionConfig>", wantErr: "Runtime must be"},
		"empty Comment":       {config: "<FunctionConfig><Comment></Comment><Runtime>cloudfront-js-1.0</Runtime></FunctionConfig>"},
		"Comment and Runtime": {config: config("c", "")},
		// The limit is in characters, not bytes.
		"longest Comment":     {config: config(strings.Repeat("é", 128), "")},
		"too long a Comment":  {config: config(strings.Repeat("é", 129), ""), wantErr: "FunctionConfig.Comment"},
		"no key value stores": {config: config("c", "<KeyValueStoreAssociations><Quantity>0</Quantity></KeyValueStoreAssociations>")},
		"a key value store": {
			config: config("c", "<KeyValueStoreAssociations><Quantity>1</Quantity><Items><KeyValueStoreAssociation>"+
				"<KeyValueStoreARN>arn:aws:cloudfront::000000000000:key-value-store/a</KeyValueStoreARN>"+
				"</KeyValueStoreAssociation></Items></KeyValueStoreAssociations>"),
			wantErr: "KeyValueStoreAssociations",
		},
	}

	for name, tc := range cases {
		body := "<CreateFunctionRequest><Name>fn</Name>" + tc.config + "<FunctionCode>" + code + "</FunctionCode></CreateFunctionRequest>"

		var req xmlCreateFunctionRequest
		if err := xml.Unmarshal([]byte(body), &req); err != nil {
			t.Fatalf("%s: Unmarshal: %v", name, err)
		}

		src, err := functionSourceFromXML(req.FunctionConfig, req.FunctionCode)
		if err == nil {
			// The runtime is checked when the version is built.
			_, err = newFunctionVersion(src)
		}

		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", name, err)
		case tc.wantErr != "" && (err == nil || errorCode(t, err) != errInvalidArgument || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("%s: err = %v, want InvalidArgument %q", name, err, tc.wantErr)
		}
	}
}

func TestDecodeEventObject(t *testing.T) {
	t.Parallel()

	encode := func(n int) *string {
		s := base64.StdEncoding.EncodeToString([]byte(strings.Repeat("x", n)))

		return &s
	}

	empty := ""

	if _, err := decodeEventObject(nil); err == nil {
		t.Error("a missing EventObject was accepted")
	}

	if got, err := decodeEventObject(&empty); err != nil || got != "" {
		t.Errorf("empty EventObject = %q, %v; want a null event", got, err)
	}

	if got, err := decodeEventObject(encode(maxFunctionEventObjectBytes)); err != nil || len(got) != maxFunctionEventObjectBytes {
		t.Errorf("EventObject of %d bytes: len %d, err %v", maxFunctionEventObjectBytes, len(got), err)
	}

	if _, err := decodeEventObject(encode(maxFunctionEventObjectBytes + 1)); err == nil {
		t.Errorf("EventObject of %d bytes was accepted", maxFunctionEventObjectBytes+1)
	}
}

func TestFunctionOutput(t *testing.T) {
	const (
		viewerRequest  = `{"context":{"eventType":"viewer-request"},"request":{}}`
		viewerResponse = `{"context":{"eventType":"viewer-response"},"request":{},"response":{}}`
		request        = `{"uri":"/a"}`
	)

	tests := map[string]struct{ event, returned, want string }{
		"request":                       {viewerRequest, request, `{"request":` + request + `}`},
		"response to a viewer request":  {viewerRequest, `{"statusCode":302}`, `{"response":{"statusCode":302}}`},
		"response to a viewer response": {viewerResponse, `{"headers":{}}`, `{"response":{"headers":{}}}`},
		"event without an event type":   {`{"request":{}}`, request, `{"request":` + request + `}`},
		"nothing returned":              {viewerRequest, ``, ``},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got, err := functionOutput(tt.event, tt.returned)
			if err != nil || got != tt.want {
				t.Errorf("functionOutput = %q, %v; want %q", got, err, tt.want)
			}
		})
	}

	// JSON.stringify gives undefined for a function or a symbol.
	for _, returned := range []string{`undefined`, `5`, `"text"`, `[]`} {
		if got, err := functionOutput(viewerRequest, returned); !errors.Is(err, errFunctionReturn) {
			t.Errorf("functionOutput(%s) = %q, %v; want %v", returned, got, err, errFunctionReturn)
		}
	}
}
