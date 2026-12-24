package sns

import (
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
)

// firstPanicsTransport panics on the first request and records the URLs of the
// later ones.
type firstPanicsTransport struct {
	sent     []string
	panicked bool
}

func (t *firstPanicsTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if !t.panicked {
		t.panicked = true

		panic("transport bug")
	}

	t.sent = append(t.sent, req.URL.String())

	return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
}

func TestHTTPDeliverer_PanicLosesOnlyItsMessage(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		transport := &firstPanicsTransport{}
		d := newHTTPDeliverer()
		d.client = &http.Client{Transport: transport}

		for _, url := range []string{"http://endpoint/1", "http://endpoint/2"} {
			d.enqueue("sub", httpRequest{url: url, header: http.Header{}})
		}

		synctest.Wait()

		// A later message finds no worker left over and starts one.
		d.enqueue("sub", httpRequest{url: "http://endpoint/3", header: http.Header{}})
		synctest.Wait()

		if want := []string{"http://endpoint/2", "http://endpoint/3"}; !slices.Equal(transport.sent, want) {
			t.Errorf("sent = %v, want %v", transport.sent, want)
		}
	})
}
