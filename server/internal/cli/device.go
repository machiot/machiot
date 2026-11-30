package cli

import (
	"fmt"
	"log/slog"
	"text/tabwriter"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
)

func newDeviceCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "device", Short: "Manage devices"}

	add := &cobra.Command{
		Use:   "add",
		Short: "Issue a one-time provisioning token for a new device",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			board, _ := cmd.Flags().GetString("board")
			name, _ := cmd.Flags().GetString("name")
			return withRegistry(cmd, func(svc *devices.Service, org orgs.Default) error {
				tok, err := svc.CreateToken(cmd.Context(), org.ID, board, name)
				if err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "Provisioning token for a %s (single use, valid until %s):\n%s\n",
					board, tok.ExpiresAt.Format(time.RFC3339), tok.Value)
				return nil
			})
		},
	}
	add.Flags().String("board", "", "board profile ID, for example esp32-devkit (required)")
	add.Flags().String("name", "", "device name (default: the device ID)")
	_ = add.MarkFlagRequired("board")

	list := &cobra.Command{
		Use:   "list",
		Short: "List devices",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return withRegistry(cmd, func(svc *devices.Service, org orgs.Default) error {
				ds, err := svc.List(cmd.Context(), org.ID)
				if err != nil {
					return err
				}
				tw := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "ID\tNAME\tBOARD\tFIRMWARE\tSTATUS")
				for _, d := range ds {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", d.ID, d.Name, d.Board, d.FWVersion, d.Status)
				}
				return tw.Flush()
			})
		},
	}

	revoke := &cobra.Command{
		Use:   "revoke <device-id>",
		Short: "Revoke a device so it can no longer connect",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withRegistry(cmd, func(svc *devices.Service, org orgs.Default) error {
				if err := svc.Revoke(cmd.Context(), org.ID, args[0]); err != nil {
					return err
				}
				fmt.Fprintf(cmd.OutOrStdout(), "revoked %s\n", args[0])
				return nil
			})
		},
	}

	cmd.AddCommand(add, list, revoke)
	return cmd
}

// withStore opens the database (migrating it when db.auto_migrate is true)
// and runs fn with the pool, the configuration and the default organisation.
func withStore(cmd *cobra.Command, fn func(*pgxpool.Pool, config.Config, orgs.Default) error) error {
	c, _, err := load(cmd)
	if err != nil {
		return err
	}
	ctx := cmd.Context()
	pool, err := store.Open(ctx, c.DB.URL, c.DB.MaxConns)
	if err != nil {
		return err
	}
	defer pool.Close()
	if c.DB.AutoMigrate {
		if err := store.Migrate(ctx, pool); err != nil {
			return err
		}
	}
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		return err
	}
	return fn(pool, c, org)
}

// withRegistry runs fn with the device registry and the default organisation.
func withRegistry(cmd *cobra.Command, fn func(*devices.Service, orgs.Default) error) error {
	return withStore(cmd, func(pool *pgxpool.Pool, c config.Config, org orgs.Default) error {
		svc := devices.NewService(pool, c.Devices.ProvisioningTokenTTL)
		svc.Events = audit.New(pool, slog.Default())
		return fn(svc, org)
	})
}
