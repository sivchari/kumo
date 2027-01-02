package execapi

import (
	"testing"
	"testing/synctest"
	"time"
)

func TestAuthorizers_ResultExpires(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var authorizers Authorizers

		authorizers.hold("k", []byte("policy"), 300*time.Second)

		time.Sleep(299 * time.Second)

		if _, ok := authorizers.held("k"); !ok {
			t.Error("result dropped before its TTL of 300 seconds")
		}

		time.Sleep(time.Second)

		if _, ok := authorizers.held("k"); ok {
			t.Error("result still held after its TTL of 300 seconds")
		}
	})
}
