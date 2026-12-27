//go:build integration

package integration

import (
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/smithy-go/logging"
)

const (
	defaultRegion   = "us-east-1"
	defaultEndpoint = "http://localhost:4566"
)

// testRegion returns the AWS region integration tests target, overridable
// via KUMO_TEST_REGION.
func testRegion() string {
	if r := os.Getenv("KUMO_TEST_REGION"); r != "" {
		return r
	}

	return defaultRegion
}

// testEndpoint returns the kumo endpoint integration tests target,
// overridable via KUMO_TEST_ENDPOINT.
func testEndpoint() string {
	if e := os.Getenv("KUMO_TEST_ENDPOINT"); e != "" {
		return e
	}

	return defaultEndpoint
}

// uniqueSuffix returns a random string of digits, for tokens and names that
// must differ between tests and from those earlier runs left on a server.
//
// The clock alone is not enough: two calls can read the same time.
func uniqueSuffix() string {
	return strconv.FormatInt(rand.Int64(), 10)
}

// uniqueName returns prefix, a hyphen and a uniqueSuffix.
func uniqueName(prefix string) string {
	return prefix + "-" + uniqueSuffix()
}

// awsConfig builds the shared aws-sdk-go-v2 config used by every AWS
// service client constructed in these integration tests.
func awsConfig(t *testing.T) aws.Config {
	t.Helper()

	cfg, err := config.LoadDefaultConfig(t.Context(),
		config.WithRegion(testRegion()),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			"test", "test", "",
		)),
	)
	if err != nil {
		t.Fatalf("failed to load config: %v", err)
	}

	logRetries(t, &cfg)

	return cfg
}

// logRetries makes the clients built from cfg write each SDK retry to the
// test log.
//
// A retried request that sees state changed by its first attempt (a lost
// response followed by a 412 or an empty receive) is otherwise invisible in a
// failing test's output.
func logRetries(t *testing.T, cfg *aws.Config) {
	t.Helper()

	var (
		mu     sync.Mutex
		closed bool
	)

	// A request still in flight in a goroutine can retry after the test has
	// returned, and t.Logf panics once the test is done. Cleanups run last
	// first, so this one, registered before any client is used, closes the
	// logger after the cleanups that issue requests.
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()

		closed = true
	})

	cfg.ClientLogMode |= aws.LogRetries
	cfg.Logger = logging.LoggerFunc(func(_ logging.Classification, format string, v ...any) {
		mu.Lock()
		defer mu.Unlock()

		if !closed {
			t.Logf("aws sdk: "+format, v...)
		}
	})
}
