package cli

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	"github.com/machiot/machiot/server/internal/store"
)

func newMigrateCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "migrate", Short: "Apply or roll back database migrations"}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "up",
			Short: "Apply all pending migrations",
			Args:  cobra.NoArgs,
			RunE:  migrateRun(store.Migrate, "migrations applied"),
		},
		&cobra.Command{
			Use:   "down",
			Short: "Roll back the most recent migration",
			Args:  cobra.NoArgs,
			RunE:  migrateRun(store.MigrateDown, "rolled back one migration"),
		},
	)
	return cmd
}

func migrateRun(fn func(context.Context, *pgxpool.Pool) error, done string) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		c, _, err := load(cmd)
		if err != nil {
			return err
		}
		pool, err := store.Open(cmd.Context(), c.DB.URL, c.DB.MaxConns)
		if err != nil {
			return err
		}
		defer pool.Close()
		if err := fn(cmd.Context(), pool); err != nil {
			return err
		}
		fmt.Fprintln(cmd.OutOrStdout(), done)
		return nil
	}
}
