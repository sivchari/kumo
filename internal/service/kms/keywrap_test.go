package kms

import (
	"bytes"
	"encoding/hex"
	"testing"
)

func mustDecodeHex(t *testing.T, s string) []byte {
	t.Helper()

	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}

	return b
}

// TestAESKeyUnwrapPad_RFC5649Vectors unwraps the examples of RFC 5649
// section 6.
func TestAESKeyUnwrapPad_RFC5649Vectors(t *testing.T) {
	t.Parallel()

	kek := mustDecodeHex(t, "5840df6e29b02af1ab493b705bf16ea1ae8338f4dcc176a8")

	tests := []struct {
		name      string
		plaintext string
		wrapped   string
	}{
		{
			name:      "20 octets",
			plaintext: "c37b7e6492584340bed12207808941155068f738",
			wrapped:   "138bdeaa9b8fa7fc61f97742e72248ee5ae6ae5360d1ae6a5f54f373fa543b6a",
		},
		{
			name:      "7 octets",
			plaintext: "466f7250617369",
			wrapped:   "afbeb0f07dfbf5419200f2ccb50bb24f",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			plaintext := mustDecodeHex(t, tt.plaintext)

			unwrapped, err := aesKeyUnwrapPad(kek, mustDecodeHex(t, tt.wrapped))
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(unwrapped, plaintext) {
				t.Errorf("unwrapped = %x, want %x", unwrapped, plaintext)
			}
		})
	}
}
