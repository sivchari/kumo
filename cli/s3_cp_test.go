package cli

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testObjectURL = "s3://b/k"

type uploadedObject struct {
	path        string
	contentType string
	body        string
}

// runS3Cp runs "kumo s3 cp" with args against a server that records the
// upload, and returns the object and the output. The object is nil when nothing
// was uploaded.
func runS3Cp(t *testing.T, stdin string, args ...string) (*uploadedObject, string, error) {
	t.Helper()

	var (
		got *uploadedObject
		out bytes.Buffer
	)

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
	root.SetOut(&out)
	root.SetErr(io.Discard)

	if err := root.Execute(); err != nil {
		return got, out.String(), fmt.Errorf("execute %q: %w", args, err)
	}

	return got, out.String(), nil
}

func TestS3Cp(t *testing.T) {
	const (
		content = "file content"
		html    = "text/html"
		bucket  = "s3://b"
		keyPath = "/b/k"
	)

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
		{"full key", []string{page, "s3://b/x/y.html"}, uploadedObject{"/b/x/y.html", html, content}},
		{"bucket only", []string{page, bucket}, uploadedObject{"/b/page.html", html, content}},
		{"bucket with slash", []string{page, "s3://b/"}, uploadedObject{"/b/page.html", html, content}},
		{"prefix", []string{page, "s3://b/x/"}, uploadedObject{"/b/x/page.html", html, content}},
		{"type from the source", []string{filepath.Join(dir, "data.json"), testObjectURL}, uploadedObject{keyPath, "application/json", content}},
		{"unknown type", []string{filepath.Join(dir, "noext"), bucket}, uploadedObject{"/b/noext", "application/octet-stream", content}},
		{"explicit type", []string{page, testObjectURL, "--content-type", "text/plain"}, uploadedObject{keyPath, "text/plain", content}},
		{"stdin", []string{"-", testObjectURL}, uploadedObject{keyPath, "application/octet-stream", "from stdin"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := runS3Cp(t, "from stdin", tt.args...)
			if err != nil {
				t.Fatalf("s3 cp %q: %v", tt.args, err)
			}

			if got == nil || *got != tt.want {
				t.Errorf("s3 cp %q uploaded %+v, want %+v", tt.args, got, tt.want)
			}
		})
	}
}

func TestS3CpOutput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name   string
		source string
		want   string
	}{
		{"file", file, "upload: " + file + " to " + testObjectURL + "\n"},
		{"stdin", "-", ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, out, err := runS3Cp(t, "", tt.source, testObjectURL)
			if err != nil || out != tt.want {
				t.Errorf("s3 cp %s printed %q, %v, want %q", tt.source, out, err, tt.want)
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
		{"missing file", []string{filepath.Join(dir, "missing"), testObjectURL}, "no such file"},
		{"directory", []string{dir, testObjectURL}, "is a directory"},
		{"download", []string{testObjectURL, "file"}, "only uploads"},
		{"local destination", []string{"a", "b"}, "want s3://bucket[/key]"},
		{"no bucket", []string{"a", "s3:///k"}, "missing bucket name"},
		{"stdin without key", []string{"-", "s3://b"}, "a full key is required"},
		{"no destination", []string{"a"}, "accepts 2 arg(s)"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := runS3Cp(t, "", tt.args...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("s3 cp %q error = %v, want it to contain %q", tt.args, err, tt.want)
			}

			if got != nil {
				t.Errorf("s3 cp %q uploaded %+v, want nothing", tt.args, got)
			}
		})
	}
}
