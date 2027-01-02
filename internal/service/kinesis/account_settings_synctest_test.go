package kinesis

import (
	"testing"
	"testing/synctest"
	"time"
)

// A commitment lasts a day at least, and warm throughput needs one.
func TestUpdateAccountSettings_MinimumDuration(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		store := NewMemoryStorage()
		if err := store.CreateStream(t.Context(), &CreateStreamRequest{StreamName: testStreamName}); err != nil {
			t.Fatal(err)
		}

		// update applies the status, or only reads the settings without one,
		// and returns the status they have then.
		update := func(status string) string {
			t.Helper()

			settings, err := store.AccountSettings(t.Context())
			if status != "" {
				settings, err = store.UpdateAccountSettings(t.Context(), status)
			}

			if err != nil {
				t.Fatal(err)
			}

			return settings.MinimumThroughputBillingCommitment.Status
		}
		warm := func() error {
			return store.UpdateStreamWarmThroughput(t.Context(), testStreamName, 100)
		}

		expectKinesisErrorCode(t, warm(), errValidation)

		_, err := store.UpdateAccountSettings(t.Context(), commitmentDisabled)
		expectKinesisErrorCode(t, err, errValidation)

		steps := []struct {
			after        time.Duration
			status, want string
		}{
			{0, commitmentEnabled, commitmentEnabled},
			{time.Hour, commitmentDisabled, commitmentEnding},
			{time.Hour, commitmentEnabled, commitmentEnabled},
			{time.Hour, commitmentDisabled, commitmentEnding},
			{21 * time.Hour, "", commitmentDisabled},
			{0, commitmentEnabled, commitmentEnabled},
			{25 * time.Hour, commitmentDisabled, commitmentDisabled},
		}

		for i, step := range steps {
			time.Sleep(step.after)

			if got := update(step.status); got != step.want {
				t.Errorf("step %d: %s, want %s", i, got, step.want)
			}
		}

		expectKinesisErrorCode(t, warm(), errValidation)
	})
}
