package cli

import (
	"os"

	"github.com/inconshreveable/mousetrap"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"

	"github.com/machiot/machiot/server/internal/config"
)

var Version = "dev"

func NewRoot(d *Desktop) *cobra.Command {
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
		addr := "127.0.0.1:8444"
		if _, v, _ := load(cmd); v != nil && v.GetString("server.local_addr") != "" {
			addr = v.GetString("server.local_addr")
		}
		return d.start(cmd.Context(), dir, addr, cmd.Name() == "serve", cmd.Name() == "serve" && !noBrowser)
	}
	root.AddCommand(newConfigCmd(), newMigrateCmd(), newServeCmd(d), newDeviceCmd(), newCmdCmd(), newUserCmd(), newUpdateCmd())
	return root
}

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
