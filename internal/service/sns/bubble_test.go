package sns

import (
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sivchari/kumo/internal/httpclient"
)

// The deliverer of kumo lives as long as the process. A connection it kept from
// a delivery inside a testing/synctest bubble would keep that bubble from
// ending, since the goroutines that serve it belong to the bubble.
//
// Neither test here runs in parallel: the switch of the connections is that of
// the whole process.
func TestHTTPDeliveries_LeaveNoConnectionInABubble(t *testing.T) {
	t.Cleanup(httpclient.UseConnectionsOnce())

	endpoint, posts := newRecordingEndpoint(t, statusOK)
	d := newHTTPDeliverer()
	req := httpRequest{url: endpoint, header: http.Header{}}

	synctest.Test(t, func(*testing.T) {
		d.enqueue("sub", req)
		d.enqueue("sub", req)
	})

	d.enqueue("sub", req)

	for range 3 {
		nextPost(t, posts)
	}
}

// Nor may it keep one while it waits for a retry: the clock of a bubble does
// not move while a goroutine of it reads from a connection.
func TestHTTPDeliveries_RetryInABubble(t *testing.T) {
	t.Cleanup(httpclient.UseConnectionsOnce())

	endpoint, posts := newRecordingEndpoint(t, func(n int) int {
		if n <= 2 {
			return http.StatusInternalServerError
		}

		return http.StatusOK
	})
	d := newHTTPDeliverer()

	synctest.Test(t, func(*testing.T) {
		// Two subscriptions, so that the connections of one are idle while the
		// other one waits.
		d.enqueue("first", httpRequest{url: endpoint, header: http.Header{}})
		d.enqueue("second", httpRequest{url: endpoint, header: http.Header{}})

		// The clock of a bubble stops when its function returns.
		time.Sleep(time.Minute)
	})

	for range 4 {
		nextPost(t, posts)
	}
}
