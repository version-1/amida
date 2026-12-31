package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"
	"github.com/version-1/amida/internal/daemon"
	"github.com/version-1/amida/internal/store"
	"github.com/version-1/amida/web"
)

func main() {
	if err := run(); err != nil {
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var port uint16
	cmd := &cobra.Command{
		Use:          "amida",
		Short:        "Serve Amida on the local machine",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			assets, err := web.Assets()
			if err != nil {
				return err
			}
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			registry, err := store.Open(cmd.Context(), filepath.Join(home, ".amida"))
			if err != nil {
				return err
			}
			defer func() { _ = registry.Close() }()
			return daemon.Run(cmd.Context(), port, assets, cmd.OutOrStdout())
		},
	}
	cmd.Flags().Uint16Var(&port, "port", 8080, "loopback port (0 selects a free port)")
	return cmd.ExecuteContext(ctx)
}
