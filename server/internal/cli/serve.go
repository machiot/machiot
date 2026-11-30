package cli

import (
	"context"

	"github.com/spf13/cobra"
	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/app"
)

func newServeCmd() *cobra.Command {
	return &cobra.Command{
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
			<-cmd.Context().Done() // SIGINT/SIGTERM, from main's signal context
			stop, cancelStop := context.WithTimeout(context.Background(), a.StopTimeout())
			defer cancelStop()
			return a.Stop(stop)
		},
	}
}
