//go:build integration

package terraform_test

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-exec/tfexec"
)

const (
	// maxInitRetries bounds how often init is re-run after a registry or
	// download failure.
	maxInitRetries = 3
	// initRetryDelay is the wait before the first retry; each later one waits
	// twice as long.
	initRetryDelay = 2 * time.Second
)

// registryFailures match the init errors a registry or a download causes, in
// output whose line breaks were replaced by spaces. Neither CLI retries all of
// them itself: Terraform requests service discovery once with a fixed timeout,
// and neither retries a response that fails while it is read, so
// TF_REGISTRY_DISCOVERY_RETRY and TF_REGISTRY_CLIENT_TIMEOUT do not suffice.
var registryFailures = []*regexp.Regexp{
	regexp.MustCompile(`could not connect to registry\.(terraform\.io|opentofu\.org): .*`),
	regexp.MustCompile(`could not query provider registry for registry\.(terraform\.io|opentofu\.org)/.*`),
	regexp.MustCompile(`Error while installing \S+ v\S+: .*(Get "https?://|giving up after \d+ attempt|unsuccessful request to \S+: (429|5\d\d)|incorrect response size|connection reset by peer|unexpected EOF|context deadline exceeded|i/o timeout).*`),
}

// registryFailure returns what in err shows a registry or download failure, or
// "" if it shows none.
func registryFailure(err error) string {
	if err == nil {
		return ""
	}

	// Both CLIs wrap their messages, so a phrase can span lines.
	message := strings.Join(strings.Fields(err.Error()), " ")

	for _, re := range registryFailures {
		if m := re.FindString(message); m != "" {
			return m
		}
	}

	return ""
}

// retryInit calls run, and calls it again while it fails with a registry or
// download failure, up to maxInitRetries times. It waits delay before the first
// retry, twice as long before each later one, and stops early when ctx is done.
func retryInit(ctx context.Context, logf func(string, ...any), delay time.Duration, run func() error) error {
	err := run()

	for attempt := 1; attempt <= maxInitRetries; attempt++ {
		failure := registryFailure(err)
		if failure == "" || ctx.Err() != nil {
			break
		}

		logf("init failed on the registry, retrying in %s (%d/%d): %s", delay, attempt, maxInitRetries, failure)

		select {
		case <-ctx.Done():
			return err
		case <-time.After(delay):
		}

		delay *= 2
		err = run()
	}

	return err
}

// initWithRetry runs tf's init through retryInit.
func initWithRetry(t *testing.T, tf *tfexec.Terraform) error {
	t.Helper()

	ctx := t.Context()

	return retryInit(ctx, t.Logf, initRetryDelay, func() error { return tf.Init(ctx) })
}

// The init errors of the two CLIs, as they print them. The first two failed CI
// runs and the next two were printed with the download host unreachable; the
// others follow the format strings of Terraform 1.9 and OpenTofu 1.11.
const (
	terraformChecksumsRefused = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v5.100.0: could not query provider
registry for registry.terraform.io/hashicorp/aws: failed to retrieve
authentication checksums for provider: the request failed after 2 attempts,
please try again later: Get
"https://releases.hashicorp.com/terraform-provider-aws/5.100.0/terraform-provider-aws_5.100.0_SHA256SUMS":
proxyconnect tcp: dial tcp 127.0.0.1:1: connect: connection refused
`
	tofuChecksumsRefused = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/archive v2.8.1: could not query provider
registry for registry.opentofu.org/hashicorp/archive: failed to retrieve
authentication checksums for provider: request failed after 2 attempts: Get
"https://github.com/opentofu/terraform-provider-archive/releases/download/v2.8.1/terraform-provider-archive_2.8.1_SHA256SUMS":
proxyconnect tcp: dial tcp 127.0.0.1:1: connect: connection refused
`
	terraformDiscoveryReset = `exit status 1

Error: Failed to query available provider packages

Could not retrieve the list of available versions for provider
hashicorp/archive: could not connect to registry.terraform.io: failed to
request discovery document: Get
"https://registry.terraform.io/.well-known/terraform.json": read tcp
10.1.0.82:49316->13.224.187.13:443: read: connection reset by peer
`
	tofuQueryTimeout = `exit status 1

Error: Failed to resolve provider packages

Could not resolve provider hashicorp/aws: could not query provider registry
for registry.opentofu.org/hashicorp/aws: context deadline exceeded
(Client.Timeout or context cancellation while reading body)
`
	terraformDownloadReset = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v5.100.0: releases.hashicorp.com: Get
"https://releases.hashicorp.com/terraform-provider-aws/5.100.0/terraform-provider-aws_5.100.0_linux_amd64.zip":
read tcp 10.1.0.82:50000->18.0.0.1:443: read: connection reset by peer
`
	tofuDownloadGivingUp = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v5.100.0: github.com: GET
https://github.com/opentofu/terraform-provider-aws/releases/download/v5.100.0/terraform-provider-aws_5.100.0_linux_amd64.zip
giving up after 3 attempt(s): EOF
`
	downloadServerError = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v5.100.0: unsuccessful request to
https://releases.hashicorp.com/terraform-provider-aws.zip: 502 Bad Gateway
`
	downloadCutShort = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v6.20.0: unexpected EOF
`
	downloadMissing = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v5.100.0: unsuccessful request to
https://releases.hashicorp.com/terraform-provider-aws.zip: 404 Not Found
`
	checksumMismatch = `exit status 1

Error: Failed to install provider

Error while installing hashicorp/aws v5.100.0: the current package for
registry.terraform.io/hashicorp/aws 5.100.0 doesn't match any of the
checksums previously recorded in the dependency lock file
`
	noMatchingRelease = `exit status 1

Error: Failed to query available provider packages

Could not retrieve the list of available versions for provider
hashicorp/aws: no available releases match the given constraints ~> 99.0
`
	unknownProvider = `exit status 1

Error: Failed to resolve provider packages

Could not resolve provider hashicorp/nope: provider registry
registry.opentofu.org does not have a provider named
registry.opentofu.org/hashicorp/nope
`
	notInMirror = `exit status 1

Error: Failed to query available provider packages

Could not retrieve the list of available versions for provider
hashicorp/random: provider registry.terraform.io/hashicorp/random was not
found in any of the search locations
`
	invalidConfig = `exit status 1

Error: Unsupported block type

  on main.tf line 3:
   3: resourc "aws_vpc" "this" {
`
)

func TestRegistryFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		output string
		want   bool
	}{
		{"terraform discovery reset", terraformDiscoveryReset, true},
		{"tofu query timeout", tofuQueryTimeout, true},
		{"terraform checksums refused", terraformChecksumsRefused, true},
		{"tofu checksums refused", tofuChecksumsRefused, true},
		{"terraform download reset", terraformDownloadReset, true},
		{"tofu download gave up", tofuDownloadGivingUp, true},
		{"download server error", downloadServerError, true},
		{"download cut short", downloadCutShort, true},
		{"download missing", downloadMissing, false},
		{"checksum mismatch", checksumMismatch, false},
		{"no matching release", noMatchingRelease, false},
		{"unknown provider", unknownProvider, false},
		{"provider not in the mirror", notInMirror, false},
		{"invalid config", invalidConfig, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if got := registryFailure(errors.New(tt.output)) != ""; got != tt.want {
				t.Fatalf("registryFailure = %v, want %v", got, tt.want)
			}
		})
	}

	if got := registryFailure(nil); got != "" {
		t.Fatalf("registryFailure(nil) = %q, want empty", got)
	}
}

func TestRetryInit(t *testing.T) {
	t.Parallel()

	transient := errors.New(terraformDiscoveryReset)
	permanent := errors.New(invalidConfig)

	tests := []struct {
		name    string
		results []error // one per call, the last one repeating
		want    error
		calls   int
	}{
		{"success", []error{nil}, nil, 1},
		{"recovers", []error{transient, transient, nil}, nil, 3},
		{"other error", []error{permanent}, permanent, 1},
		{"other error after a retry", []error{transient, permanent}, permanent, 2},
		{"keeps failing", []error{transient}, transient, maxInitRetries + 1},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			calls := 0
			err := retryInit(t.Context(), t.Logf, time.Millisecond, func() error {
				calls++

				return tt.results[min(calls, len(tt.results))-1]
			})

			if !errors.Is(err, tt.want) || calls != tt.calls {
				t.Fatalf("retryInit = %v after %d calls, want %v after %d", err, calls, tt.want, tt.calls)
			}
		})
	}
}

func TestRetryInit_ContextDone(t *testing.T) {
	t.Parallel()

	ctx, cancel := context.WithCancel(t.Context())
	transient := errors.New(tofuQueryTimeout)
	calls := 0

	// The log call precedes the wait, so cancelling there interrupts it.
	err := retryInit(ctx, func(string, ...any) { cancel() }, time.Hour, func() error {
		calls++

		return transient
	})

	if !errors.Is(err, transient) || calls != 1 {
		t.Fatalf("retryInit = %v after %d calls, want the first error after 1", err, calls)
	}
}
