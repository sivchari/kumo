package cli

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type uploadedObject struct {
	path        string
	contentType string
	body        string
}

// runS3Cp runs "kumo s3 cp" with args against a server that records the
// upload. The returned object is nil when nothing was uploaded.
func runS3Cp(t *testing.T, stdin string, args ...string) (*uploadedObject, error) {
	t.Helper()

	var got *uploadedObject

	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}

		got = &uploadedObject{path: r.URL.Path, contentType: r.Header.Get("Content-Type"), body: string(body)}
	}))
	defer srv.Close()

	root := NewRootCmd()
	root.SetArgs(append([]string{"s3", "cp", "--endpoint-url", srv.URL}, args...))
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(io.Discard)
	root.SetErr(io.Discard)

	err := root.Execute()

	//nolint:wrapcheck // The tests assert on the error as the user sees it.
	return got, err
}

//nolint:goconst // Literal arguments and results read better in the table.
func TestS3Cp(t *testing.T) {
	const content = "file content"

	dir := t.TempDir()
	for _, name := range []string{"page.html", "data.json", "noext"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	page := filepath.Join(dir, "page.html")

	tests := []struct {
		name string
		args []string
		want uploadedObject
	}{
		{"full key", []string{page, "s3://b/x/y.html"}, uploadedObject{"/b/x/y.html", "text/html", content}},
		{"bucket only", []string{page, "s3://b"}, uploadedObject{"/b/page.html", "text/html", content}},
		{"bucket with slash", []string{page, "s3://b/"}, uploadedObject{"/b/page.html", "text/html", content}},
		{"prefix", []string{page, "s3://b/x/"}, uploadedObject{"/b/x/page.html", "text/html", content}},
		{"type from the source", []string{filepath.Join(dir, "data.json"), "s3://b/k"}, uploadedObject{"/b/k", "application/json", content}},
		{"unknown type", []string{filepath.Join(dir, "noext"), "s3://b"}, uploadedObject{"/b/noext", "application/octet-stream", content}},
		{"explicit type", []string{page, "s3://b/k", "--content-type", "text/plain"}, uploadedObject{"/b/k", "text/plain", content}},
		{"stdin", []string{"-", "s3://b/k"}, uploadedObject{"/b/k", "application/octet-stream", "from stdin"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runS3Cp(t, "from stdin", tt.args...)
			if err != nil {
				t.Fatalf("s3 cp %q: %v", tt.args, err)
			}

			if got == nil || *got != tt.want {
				t.Errorf("s3 cp %q uploaded %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}

func TestS3CpErrors(t *testing.T) {
	dir := t.TempDir()

	tests := []struct {
		name string
		args []string
		want string
	}{
		{"missing file", []string{filepath.Join(dir, "missing"), "s3://b/k"}, "no such file"},
		{"directory", []string{dir, "s3://b/k"}, "is a directory"},
		{"download", []string{"s3://b/k", "file"}, "only uploads"},
		{"local destination", []string{"a", "b"}, "want s3://bucket[/key]"},
		{"no bucket", []string{"a", "s3:///k"}, "missing bucket name"},
		{"stdin without key", []string{"-", "s3://b"}, "a full key is required"},
		{"no destination", []string{"a"}, "accepts 2 arg(s)"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := runS3Cp(t, "", tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("s3 cp %q error = %v, want it to contain %q", tt.args, err, tt.want)
			}

			if got != nil {
				t.Errorf("s3 cp %q uploaded %+v, want nothing", tt.args, got)
			}
		})
	}
}
