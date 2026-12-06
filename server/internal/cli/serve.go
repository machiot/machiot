package cli

import (
	"context"

	"github.com/spf13/cobra"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/app"
)

func newServeCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Run the server",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			c, _, err := load(cmd)
			if err != nil {
				return err
			}
			c.Version = Version // the fwbuild handshake compares against it
			a := fx.New(app.Options(c))
			if err := a.Err(); err != nil {
				return err
			}
			start, cancel := context.WithTimeout(context.Background(), a.StartTimeout())
			defer cancel()
			if err := a.Start(start); err != nil {
				return err // Fx has already stopped whatever had started
			}
			if desktop, _ := cmd.Root().PersistentFlags().GetBool("desktop"); desktop {
				if noBrowser, _ := cmd.Flags().GetBool("no-browser"); !noBrowser && !browserOpened {
					openBrowser(c.Server.LocalAddr)
				}
			}
			select {
			case <-cmd.Context().Done(): // SIGINT/SIGTERM, from main's signal context
			case <-a.Done(): // fx.Shutdowner (e.g. desktop updater)
			}
			stop, cancelStop := context.WithTimeout(context.Background(), a.StopTimeout())
			defer cancelStop()
			return a.Stop(stop)
		},
	}
	cmd.Flags().Bool("no-browser", false, "with --desktop, do not open the dashboard in a browser")
	return cmd
}
