package ec2

import (
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRequireEC2Parameter(t *testing.T) {
	t.Parallel()

	t.Run("present", func(t *testing.T) {
		t.Parallel()

		rec := httptest.NewRecorder()

		if !requireEC2Parameter(rec, false, "ImageId") {
			t.Error("requireEC2Parameter reported a present parameter as missing")
		}

		if rec.Body.Len() != 0 {
			t.Errorf("a present parameter wrote %q", rec.Body.String())
		}
	})

	t.Run("missing", func(t *testing.T) {
		t.Parallel()

		rec := httptest.NewRecorder()

		if requireEC2Parameter(rec, true, "ImageId") {
			t.Fatal("requireEC2Parameter accepted a missing parameter")
		}

		if rec.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want %d", rec.Code, http.StatusBadRequest)
		}

		var resp XMLErrorResponse
		if err := xml.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}

		if got := resp.Errors.Error; got.Code != errCodeMissingParameter || got.Message != "The request must contain the parameter ImageId" {
			t.Errorf("error = %+v, want MissingParameter naming ImageId", got)
		}
	})
}
