package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/machiot/machiot/server/internal/config"
)

func newConfigCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "config", Short: "Inspect configuration"}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "print",
			Short: "Print the merged configuration with secrets redacted",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				c, v, err := load(cmd)
				if v == nil {
					return err
				}
				config.Print(cmd.OutOrStdout(), v, c)
				return err
			},
		},
		&cobra.Command{
			Use:   "validate",
			Short: "Validate the configuration and exit",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				if _, _, err := load(cmd); err != nil {
					return err
				}
				fmt.Fprintln(cmd.OutOrStdout(), "configuration is valid")
				return nil
			},
		},
	)
	return cmd
}
