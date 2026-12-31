package main

import (
	"context"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
	"github.com/version-1/amida/internal/cli"
	"github.com/version-1/amida/internal/daemon"
	"github.com/version-1/amida/internal/project"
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
	var instanceDir string
	var manageProjects bool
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
			config := daemon.Config{Dir: filepath.Join(home, ".amida")}
			if manageProjects || instanceDir != "" {
				config.Projects = project.Service{Store: registry}
			}
			if instanceDir != "" {
				instance, err := registry.InstanceByPath(cmd.Context(), instanceDir)
				if err != nil {
					return err
				}
				config.Instance = instance.ID
			}
			config.OwnsRun = func(ctx context.Context, instance uuid.UUID, id string) bool {
				run, err := uuid.Parse(id)
				if err != nil {
					return false
				}
				_, err = registry.ReadRun(ctx, store.RunKey{InstanceID: instance, RunID: run})
				return err == nil
			}
			return daemon.Run(cmd.Context(), port, assets, cmd.OutOrStdout(), config)
		},
	}
	cli.AddCommands(cmd, &port)
	cmd.PersistentFlags().Uint16Var(&port, "port", 8080, "loopback port (0 selects a free port)")
	cmd.Flags().StringVar(&instanceDir, "instance", "", "registered instance directory for API access")
	cmd.Flags().BoolVar(&manageProjects, "manage-projects", false, "allow listing, creating and registering projects only")
	cmd.MarkFlagsMutuallyExclusive("instance", "manage-projects")
	return cmd.ExecuteContext(ctx)
}
