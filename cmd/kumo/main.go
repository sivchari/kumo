// Package main is the entry point for the kumo CLI.
package main

import (
	"fmt"
	"os"
	_ "time/tzdata" // The Docker images have no zone files to load a schedule's time zone from.

	"github.com/spf13/cobra"

	kumocli "github.com/sivchari/kumo/cli"
	_ "github.com/sivchari/kumo/internal/registry" // Register all services via init().
	"github.com/sivchari/kumo/internal/server"
	"github.com/sivchari/kumo/internal/service"
)

func main() {
	root := kumocli.NewRootCmd()

	// Root command starts the server when no CLI subcommand is matched.
	// Docker uses `kumo --host 0.0.0.0 --port 4566`, so we accept these flags.
	root.RunE = func(cmd *cobra.Command, _ []string) error {
		// Refuse to start rather than fall back to the default account ID, which
		// would hand out ARNs the operator did not ask for.
		if err := service.ValidateAccountID(); err != nil {
			return fmt.Errorf("invalid configuration: %w", err)
		}

		cfg := server.DefaultConfig()

		if host, _ := cmd.Flags().GetString("host"); host != "" {
			cfg.Host = host
		}

		if cmd.Flags().Changed("port") {
			cfg.Port, _ = cmd.Flags().GetInt("port")
		}

		srv := server.New(cfg)

		if err := srv.Run(); err != nil {
			return fmt.Errorf("server failed: %w", err)
		}

		return nil
	}

	// Server flags live on each command that actually starts the server, not
	// on root.PersistentFlags, so client subcommands (s3, acm, ...) do not
	// inherit them.
	addServerFlags := func(c *cobra.Command) {
		c.Flags().String("host", "", "Server host (overrides KUMO_HOST)")
		c.Flags().Int("port", 0, "Server port (overrides KUMO_PORT)")
	}

	addServerFlags(root)

	serveCmd := &cobra.Command{
		Use:   "serve",
		Short: "Start the kumo server",
		Args:  cobra.NoArgs,
		RunE:  root.RunE,
	}
	addServerFlags(serveCmd)

	root.AddCommand(serveCmd)

	if err := root.Execute(); err != nil {
		os.Exit(1)
	}
}
