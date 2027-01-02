package elbv2

import "testing"

// A line of the data file that names a cipher list or a protocol set that does
// not exist gives a policy without it, which no request fails on.
func TestSSLPolicies_EveryPolicyIsComplete(t *testing.T) {
	t.Parallel()

	seen := map[string]bool{}

	for _, p := range sslPolicies() {
		if seen[p.Name] {
			t.Errorf("%s is listed twice", p.Name)
		}

		seen[p.Name] = true

		if len(p.Ciphers.Members) == 0 || len(p.SslProtocols.Members) == 0 {
			t.Errorf("%s has %d ciphers and protocols %v", p.Name, len(p.Ciphers.Members), p.SslProtocols.Members)
		}
	}

	// New listeners get this one.
	if !seen[defaultSslPolicy] {
		t.Errorf("%s is not listed", defaultSslPolicy)
	}
}
