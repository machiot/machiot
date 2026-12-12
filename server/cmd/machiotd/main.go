package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/machiot/machiot/server/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	var desktop cli.Desktop
	err := cli.NewRoot(&desktop).ExecuteContext(ctx)
	stop()
	desktop.Close()
	if err != nil {
		os.Exit(1)
	}
}
