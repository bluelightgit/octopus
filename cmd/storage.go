package cmd

import (
	"fmt"

	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/spf13/cobra"
)

func init() {
	storage := &cobra.Command{Use: "storage", Short: "Manage Octopus file storage"}
	storage.AddCommand(&cobra.Command{
		Use:   "migrate-relay-bodies",
		Short: "Copy and verify existing local relay bodies in the configured S3 bucket",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := conf.Load(cfgFile); err != nil {
				return err
			}
			ctx := cmd.Context()
			if err := conf.AppConfig.RelayBodyStorage.Init(ctx); err != nil {
				return err
			}
			if conf.AppConfig.RelayBodyStorage.Objects() == nil {
				return fmt.Errorf("set relay_body_storage.backend to s3 for the migration")
			}
			config := conf.AppConfig.Database
			if err := db.InitDB(config.Type, config.Path, conf.IsDebug()); err != nil {
				return err
			}
			defer db.Close()
			result, err := op.MigrateRelayBodies(ctx)
			cmd.Printf("Verified %d relay bodies in S3 (%d newly copied).\n", result.Verified, result.Copied)
			return err
		},
	})
	rootCmd.AddCommand(storage)
}
