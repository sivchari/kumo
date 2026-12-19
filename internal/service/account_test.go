package service

import "testing"

func TestResolveAccountID_FromEnv(t *testing.T) {
	tests := []struct {
		name    string
		env     string
		want    string
		wantErr bool
	}{
		{name: "valid override", env: "123456789012", want: "123456789012"},
		{name: "invalid is an error, not the default", env: "not-an-id", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(AccountIDEnv, tt.env)

			got, err := resolveAccountID()
			if (err != nil) != tt.wantErr {
				t.Fatalf("resolveAccountID() error = %v, wantErr %v", err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("resolveAccountID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestResolveAccountID_Unset(t *testing.T) {
	t.Setenv(AccountIDEnv, "")

	got, err := resolveAccountID()
	if err != nil {
		t.Fatalf("resolveAccountID() error = %v", err)
	}

	if got != DefaultAccountID {
		t.Errorf("resolveAccountID() = %q, want %q", got, DefaultAccountID)
	}
}

func TestParseAccountID(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{name: "empty uses default", in: "", want: DefaultAccountID},
		{name: "valid", in: "123456789012", want: "123456789012"},
		{name: "leading zeros kept", in: "000000000001", want: "000000000001"},
		{name: "too short", in: "12345678901", wantErr: true},
		{name: "too long", in: "1234567890123", wantErr: true},
		{name: "letters", in: "12345678901a", wantErr: true},
		{name: "whitespace", in: " 23456789012", wantErr: true},
		{name: "non-ASCII digits", in: "１２３４５６７８９０１２", wantErr: true},
		{name: "sign", in: "-12345678901", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			got, err := parseAccountID(tt.in)
			if (err != nil) != tt.wantErr {
				t.Fatalf("parseAccountID(%q) error = %v, wantErr %v", tt.in, err, tt.wantErr)
			}

			if got != tt.want {
				t.Errorf("parseAccountID(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
