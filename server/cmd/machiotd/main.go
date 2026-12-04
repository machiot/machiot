// Command machiotd is the Machiot server.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/machiot/machiot/server/internal/cli"
)

func main() {
	// Ctrl+C or SIGTERM ends every command's context: serve shuts down
	// gracefully, other commands cancel their database work.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := cli.NewRoot().ExecuteContext(ctx)
	stop()
	cli.Close() // stops the --desktop PostgreSQL
	if err != nil {
		os.Exit(1)
	}
}
