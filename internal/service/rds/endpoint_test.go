package rds

import (
	"strings"
	"testing"
)

// TestEndpointFor_Backend covers where KUMO_RDS_BACKEND sends an instance, and
// that a value it cannot use leaves the AWS-shaped endpoint.
func TestEndpointFor_Backend(t *testing.T) {
	const (
		engine      = "postgres"
		defaultPort = 5432
		awsShaped   = ""
	)

	tests := []struct {
		name, backend, engine, host string
		port                        int32
	}{
		{name: "one for all engines", backend: "127.0.0.1:5433", engine: engine, host: "127.0.0.1", port: 5433},
		{name: "the entry of the engine", backend: "postgres=pg.local:15432,mysql=my.local:13306", engine: "mysql", host: "my.local", port: 13306},
		{name: "the engine beats the global one", backend: "global.local:1,postgres=pg.local:2", engine: engine, host: "pg.local", port: 2},
		{name: "underscores for dashes", backend: "aurora_postgresql=aurora.local:3", engine: "aurora-postgresql", host: "aurora.local", port: 3},
		{name: "URL", backend: "http://127.0.0.1:5432", engine: engine, host: awsShaped, port: defaultPort},
		{name: "no host", backend: ":5433", engine: engine, host: awsShaped, port: defaultPort},
		{name: "port out of range", backend: "db.local:65536", engine: engine, host: awsShaped, port: defaultPort},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("KUMO_RDS_BACKEND", tt.backend)

			host, port := endpointFor(tt.engine, "my-db", defaultPort)

			matches := host == tt.host
			if tt.host == awsShaped {
				matches = strings.HasPrefix(host, "my-db.") && strings.HasSuffix(host, ".us-east-1.rds.amazonaws.com")
			}

			if !matches || port != tt.port {
				t.Errorf("endpointFor = %s:%d, want %q:%d", host, port, tt.host, tt.port)
			}
		})
	}
}
