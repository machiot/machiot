package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/machiot/machiot/loopfmt"
	"github.com/machiot/machiot/profiles"
	"github.com/machiot/machiot/server/internal/loadtest"
	"github.com/machiot/machiot/server/internal/sim"
)

func main() {
	server := flag.String("server", "http://localhost:8443", "server URL, used to provision on first run")
	token := flag.String("token", "", "one-time token from `machiotd device add` (first run only)")
	board := flag.String("board", "esp32-devkit", "board profile ID (first run only; then taken from --creds)")
	fw := flag.String("fw", "0.0.0-sim", "firmware version to report")
	creds := flag.String("creds", "machiotsim.json", "file holding the device ID and secret (written on first run, mode 0600)")
	count := flag.Int("count", 1, "number of devices; above 1 runs a fleet from --creds (default machiotsim-fleet.json)")
	apiToken := flag.String("api-token", "", "fleet mode: an Admin API token with devices:write, used to create missing devices (or MACHIOTSIM_API_TOKEN)")
	transport := flag.String("transport", "mqtt", "mqtt, ws or http; a fleet accepts a comma-separated list, used round-robin")
	url := flag.String("url", "", "endpoint URL (default: the endpoint for --transport returned at provisioning)")
	chaos := flag.String("chaos", "", "misbehave: drop-link, clock-skew, replay, duplicate, slow-link, flood (comma-separated, each optionally =value)")
	telem := flag.Duration("telemetry", 0, "send a telem message this often (0: never)")
	stats := flag.Duration("stats", 0, "send a task-manager stats report this often (0: never)")
	drive := flag.String("drive", "", "single device: toggle input pins, pin=period comma-separated (e.g. 4=2s,5=500ms)")
	loopFile := flag.String("loop", "", "single device: run as a loop build with this node file (spec/loop/device-loop.json format)")
	otaRollback := flag.Int("ota-rollback", 0, "the first N devices revert every OTA update (single device: N > 0)")
	load := flag.Duration("load", 0, "fleet mode: send ping commands for this long, then write a report and exit")
	rate := flag.Float64("rate", 20, "fleet mode with --load: commands per second")
	metricsURL := flag.String("metrics", "", "fleet mode with --load: the server's /metrics URL, for CPU and memory")
	report := flag.String("report", "", "fleet mode with --load: write the Markdown report here (default stdout)")
	devices := flag.String("devices", "", "benchmark real boards: comma-separated device IDs to ping with --load, instead of simulating devices")
	flag.Parse()
	if *apiToken == "" {
		*apiToken = os.Getenv("MACHIOTSIM_API_TOKEN")
	}
	trs := strings.Split(*transport, ",")

	ch, err := sim.ParseChaos(*chaos)
	if err != nil {
		fmt.Fprintln(os.Stderr, "machiotsim:", err)
		os.Exit(2)
	}
	dr, err := sim.ParseDrive(*drive)
	if err != nil {
		fmt.Fprintln(os.Stderr, "machiotsim:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	if *devices != "" {
		if *load == 0 || *apiToken == "" {
			err = fmt.Errorf("--devices needs --load and --api-token")
		} else {
			err = loadReport(ctx, loadtest.Options{Server: *server, Bearer: "Bearer " + *apiToken, Devices: strings.Split(*devices, ","),
				Duration: *load, Rate: *rate, MetricsURL: *metricsURL, Log: slog.Default()}, *report)
		}
	} else if *count > 1 || flagSet("api-token") {
		path := *creds
		if !flagSet("creds") {
			path = "machiotsim-fleet.json"
		}
		if *loopFile != "" {
			err = fmt.Errorf("--loop needs a single device")
		} else if *url != "" && len(trs) > 1 {
			err = fmt.Errorf("--url needs a single --transport")
		} else {
			err = runFleet(ctx, fleetArgs{server: *server, apiToken: *apiToken, board: *board, fw: *fw, creds: path,
				count: max(*count, 1), transports: trs, url: *url, chaos: ch, telemetry: *telem, stats: *stats,
				otaRollbacks: *otaRollback, load: *load, rate: *rate, metrics: *metricsURL, report: *report})
		}
	} else if len(trs) > 1 {
		err = fmt.Errorf("one device uses one transport; add --count for a mixed fleet")
	} else {
		err = run(ctx, *server, *token, *board, *fw, *creds, *transport, *url, ch, *telem, *stats, *otaRollback, dr, *loopFile)
	}
	stop()
	if err != nil {
		fmt.Fprintln(os.Stderr, "machiotsim:", err)
		os.Exit(1)
	}
}

func flagSet(name string) (set bool) {
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}

func run(ctx context.Context, server, token, board, fw, path, transport, url string, chaos sim.Chaos, telemetry, stats time.Duration, otaRollback int, drive map[int]time.Duration, loopFile string) error {
	c, err := sim.LoadCreds(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) && token != "":
		if c, err = sim.Provision(ctx, server, token, board, fw); err != nil {
			return err
		}
		if err := sim.SaveCreds(path, c); err != nil {
			fmt.Fprintf(os.Stderr, "could not save credentials; save this as %s yourself:\n{\"device_id\":%q,\"secret\":%q,\"board\":%q}\n", path, c.DeviceID, c.Secret, c.Board)
			return err
		}
		fmt.Printf("provisioned %s; credentials saved to %s\n", c.DeviceID, path)
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%s not found: pass --token from `machiotd device add` to provision a device", path)
	case err == nil && token != "":
		fmt.Fprintf(os.Stderr, "machiotsim: %s exists; ignoring --token and --board (delete the file to provision a new device)\n", path)
	case err != nil:
		return err
	}
	prof, err := profiles.Load(c.Board)
	if err != nil {
		return err
	}
	if url == "" {
		url = c.Endpoints[transport]
	}
	if url == "" {
		return fmt.Errorf("the server advertised no %s endpoint; pass --url", transport)
	}
	var nodes []loopfmt.Node
	if loopFile != "" {
		raw, err := os.ReadFile(loopFile)
		if err != nil {
			return err
		}
		if nodes, err = loopfmt.ParseNodes(raw); err != nil {
			return err
		}
	}
	s, err := sim.Start(sim.Options{URL: url, DeviceID: c.DeviceID, Secret: c.Secret, Profile: prof, FW: fw, Log: slog.Default(), Chaos: chaos,
		TelemetryEvery: telemetry, StatsEvery: stats, OTARollback: otaRollback > 0, Drive: drive, Loop: nodes})
	if err != nil {
		return err
	}
	<-ctx.Done()
	s.Close()
	return nil
}
