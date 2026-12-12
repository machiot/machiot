package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/machiot/machiot/server/internal/loadtest"
	"github.com/machiot/machiot/server/internal/sim"
)

type fleetArgs struct {
	server, apiToken, board, fw, creds string
	count                              int
	transports                         []string
	url                                string
	chaos                              sim.Chaos
	telemetry                          time.Duration
	stats                              time.Duration
	otaRollbacks                       int
	load                               time.Duration
	rate                               float64
	metrics, report                    string
}

func runFleet(ctx context.Context, a fleetArgs) error {
	if a.load > 0 && a.apiToken == "" {
		return fmt.Errorf("--load sends commands over REST; pass --api-token")
	}
	cs, err := sim.LoadFleet(a.creds)
	if err != nil {
		return err
	}
	if len(cs) < a.count {
		if a.apiToken == "" {
			return fmt.Errorf("%s holds %d devices; pass --api-token (an Admin token with devices:write) to create %d more", a.creds, len(cs), a.count-len(cs))
		}
		cs, err = sim.GrowFleet(ctx, a.server, "Bearer "+a.apiToken, a.board, a.fw, cs, a.count)
		if serr := sim.SaveFleet(a.creds, cs); serr != nil && err == nil {
			err = serr
		}
		if err != nil {
			return fmt.Errorf("provisioned %d of %d devices (saved to %s): %w", len(cs), a.count, a.creds, err)
		}
	}
	cs = cs[:a.count]
	urls := map[string]string{}
	if a.url != "" {
		urls[a.transports[0]] = a.url
	}
	f := sim.StartFleet(cs, sim.FleetOptions{Transports: a.transports, URLs: urls, FW: a.fw, Chaos: a.chaos,
		TelemetryEvery: a.telemetry, StatsEvery: a.stats, OTARollbacks: a.otaRollbacks, Log: slog.Default()})
	defer f.Close()
	fmt.Fprintf(os.Stderr, "%d devices connected, %d failed\n", len(f.Sims), f.Failed)
	if a.load == 0 {
		<-ctx.Done()
		return nil
	}
	ids := make([]string, len(cs))
	for i, c := range cs {
		ids[i] = c.DeviceID
	}
	return loadReport(ctx, loadtest.Options{Server: a.server, Bearer: "Bearer " + a.apiToken, Devices: ids,
		Duration: a.load, Rate: a.rate, MetricsURL: a.metrics, Log: slog.Default()}, a.report)
}

// loadReport sends ping commands to o.Devices, simulated or real boards, and
// writes the Markdown report to path (stdout when empty).
func loadReport(ctx context.Context, o loadtest.Options, path string) error {
	r, err := loadtest.Run(ctx, o)
	if err != nil {
		return err
	}
	if path == "" {
		_, err = fmt.Print(r.Markdown())
		return err
	}
	return os.WriteFile(path, []byte(r.Markdown()), 0o644)
}
