// Package cli implements the machiotd command line.
package cli

import (
	"os"

	"github.com/inconshreveable/mousetrap"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/machiot/machiot/server/internal/config"
)

// Version is the server version. Release builds set it at link time:
//
//	-ldflags "-X github.com/machiot/machiot/server/internal/cli.Version=1.2.3"
var Version = "dev"

// NewRoot returns the machiotd root command.
func NewRoot() *cobra.Command {
	// Cobra refuses to run when Explorer started it, which is how the Start menu and desktop shortcuts start
	// Machiot. Opening machiotd.exe itself, with no arguments, starts desktop mode like the shortcut.
	cobra.MousetrapHelpText = ""
	if len(os.Args) == 1 && mousetrap.StartedByExplorer() {
		os.Args = append(os.Args, "--desktop", "serve")
	}
	root := &cobra.Command{
		Use:          "machiotd",
		Short:        "machiot server",
		Version:      Version,
		SilenceUsage: true,
	}
	root.PersistentFlags().String("config", "", "config file (default ./machiot.yaml, then /etc/machiotd/machiot.yaml)")
	root.PersistentFlags().Bool("dev", false, "development mode: plaintext listeners (sets server.dev_mode)")
	root.PersistentFlags().Bool("desktop", false, "run on a private, embedded PostgreSQL with local defaults (no setup needed)")
	root.PersistentFlags().String("data-dir", "", "desktop mode data directory (default <user config dir>/machiot)")
	root.PersistentPreRunE = func(cmd *cobra.Command, _ []string) error {
		flags := cmd.Root().PersistentFlags()
		if on, _ := flags.GetBool("desktop"); !on {
			return nil
		}
		dir, _ := flags.GetString("data-dir")
		noBrowser, _ := cmd.Flags().GetBool("no-browser")
		return startDesktop(cmd.Context(), dir, cmd.Name() == "serve", cmd.Name() == "serve" && !noBrowser)
	}
	root.AddCommand(newConfigCmd(), newMigrateCmd(), newServeCmd(), newDeviceCmd(), newCmdCmd(), newUserCmd(), newUpdateCmd())
	return root
}

// load reads the configuration for cmd. It returns the Viper instance even
// when validation fails, so callers can still show what was loaded.
func load(cmd *cobra.Command) (config.Config, *viper.Viper, error) {
	v := viper.New()
	flags := cmd.Root().PersistentFlags()
	if err := v.BindPFlag("server.dev_mode", flags.Lookup("dev")); err != nil {
		return config.Config{}, nil, err
	}
	file, err := flags.GetString("config")
	if err != nil {
		return config.Config{}, nil, err
	}
	c, err := config.Load(v, file)
	return c, v, err
}
