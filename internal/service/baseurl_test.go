package service

import (
	"testing"
)

const wantLocalhost4599 = "http://localhost:4599"

func TestBaseURL_EnvFallback(t *testing.T) {
	tests := []struct {
		name string
		host string
		port string
		want string
	}{
		{name: "defaults", want: "http://localhost:4566"},
		{name: "port only", port: "4599", want: wantLocalhost4599},
		{name: "invalid port keeps default", port: "abc", want: "http://localhost:4566"},
		{name: "wildcard host", host: "0.0.0.0", port: "4599", want: wantLocalhost4599},
		{name: "ipv6 wildcard host", host: "::", port: "4599", want: wantLocalhost4599},
		{name: "explicit host", host: "kumo", port: "4599", want: "http://kumo:4599"},
		{name: "loopback ip", host: "127.0.0.1", want: "http://127.0.0.1:4566"},
		{name: "ipv6 host", host: "::1", port: "4599", want: "http://[::1]:4599"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverURL.Store(nil)
			t.Setenv(EnvHost, tt.host)
			t.Setenv(EnvPort, tt.port)

			if got := BaseURL(); got != tt.want {
				t.Errorf("BaseURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSetListenAddress(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		want    string
		wantErr bool
	}{
		{name: "wildcard bind", addr: "0.0.0.0:4599", want: wantLocalhost4599},
		{name: "ipv6 wildcard bind", addr: "[::]:4600", want: "http://localhost:4600"},
		{name: "empty host", addr: ":4601", want: "http://localhost:4601"},
		{name: "specific host", addr: "127.0.0.1:4602", want: "http://127.0.0.1:4602"},
		{name: "ipv6 loopback", addr: "[::1]:4603", want: "http://[::1]:4603"},
		{name: "missing port", addr: "localhost", wantErr: true},
		{name: "non-numeric port", addr: "localhost:http", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverURL.Store(nil)
			t.Cleanup(func() { serverURL.Store(nil) })

			// The environment must not leak into a started server's URL.
			t.Setenv(EnvHost, "other")
			t.Setenv(EnvPort, "1")

			err := SetListenAddress(tt.addr)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("SetListenAddress(%q) error = nil, want error", tt.addr)
				}

				return
			}

			if err != nil {
				t.Fatalf("SetListenAddress(%q) error = %v", tt.addr, err)
			}

			if got := BaseURL(); got != tt.want {
				t.Errorf("BaseURL() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEnvListenAddress(t *testing.T) {
	t.Setenv(EnvHost, "")
	t.Setenv(EnvPort, "")

	host, port := EnvListenAddress()
	if host != DefaultHost || port != DefaultPort {
		t.Errorf("EnvListenAddress() = %q, %d, want %q, %d", host, port, DefaultHost, DefaultPort)
	}

	t.Setenv(EnvHost, "127.0.0.1")
	t.Setenv(EnvPort, "4599")

	host, port = EnvListenAddress()
	if host != "127.0.0.1" || port != 4599 {
		t.Errorf("EnvListenAddress() = %q, %d, want 127.0.0.1, 4599", host, port)
	}
}
