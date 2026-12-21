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

// TestAESKeyWrapPad_RFC5649Vectors checks the examples of RFC 5649 section 6.
func TestAESKeyWrapPad_RFC5649Vectors(t *testing.T) {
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
			want := mustDecodeHex(t, tt.wrapped)

			got, err := aesKeyWrapPad(kek, plaintext)
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(got, want) {
				t.Errorf("wrapped = %x, want %x", got, want)
			}

			unwrapped, err := aesKeyUnwrapPad(kek, want)
			if err != nil {
				t.Fatal(err)
			}

			if !bytes.Equal(unwrapped, plaintext) {
				t.Errorf("unwrapped = %x, want %x", unwrapped, plaintext)
			}
		})
	}
}

func TestAESKeyWrapPad_RoundTrip(t *testing.T) {
	t.Parallel()

	kek := bytes.Repeat([]byte{0x42}, 32)

	for n := 1; n <= 40; n++ {
		plaintext := bytes.Repeat([]byte{byte(n)}, n)

		wrapped, err := aesKeyWrapPad(kek, plaintext)
		if err != nil {
			t.Fatalf("wrap %d bytes: %v", n, err)
		}

		unwrapped, err := aesKeyUnwrapPad(kek, wrapped)
		if err != nil {
			t.Fatalf("unwrap %d bytes: %v", n, err)
		}

		if !bytes.Equal(unwrapped, plaintext) {
			t.Errorf("%d bytes: unwrapped = %x, want %x", n, unwrapped, plaintext)
		}
	}
}

func TestAESKeyUnwrapPad_Rejects(t *testing.T) {
	t.Parallel()

	kek := bytes.Repeat([]byte{0x42}, 32)

	wrapped, err := aesKeyWrapPad(kek, bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}

	tampered := bytes.Clone(wrapped)
	tampered[len(tampered)-1] ^= 1

	tests := []struct {
		name    string
		kek     []byte
		wrapped []byte
	}{
		{name: "tampered", kek: kek, wrapped: tampered},
		{name: "wrong key", kek: bytes.Repeat([]byte{0x43}, 32), wrapped: wrapped},
		{name: "too short", kek: kek, wrapped: wrapped[:8]},
		{name: "not a multiple of 8", kek: kek, wrapped: wrapped[:len(wrapped)-1]},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if _, err := aesKeyUnwrapPad(tt.kek, tt.wrapped); err == nil {
				t.Error("expected an error")
			}
		})
	}
}
