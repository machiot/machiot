package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/spf13/cobra"

	"github.com/machiot/machiot/server/internal/commands"
	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/pins"
)

func newCmdCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "cmd", Short: "Send commands to devices"}

	send := &cobra.Command{
		Use:   "send <device-id> <command> [args-json]",
		Short: "Send a command to a device and wait for its ack",
		Example: `  machiotd cmd send 01JC6Z7Q8M2W3X4Y5Z6A7B8C9D pin.mode '{"p":2,"m":"output"}'
  machiotd cmd send 01JC6Z7Q8M2W3X4Y5Z6A7B8C9D pin.write '{"p":2,"v":1}'`,
		Args: cobra.RangeArgs(2, 3),
		RunE: func(cmd *cobra.Command, args []string) error {
			ttl, _ := cmd.Flags().GetDuration("ttl")
			waitFor, _ := cmd.Flags().GetDuration("wait")
			raw := json.RawMessage(`{}`)
			if len(args) == 3 {
				raw = json.RawMessage(args[2])
			}
			return withStore(cmd, func(pool *pgxpool.Pool, c config.Config, org orgs.Default) error {
				ctx, out := cmd.Context(), cmd.OutOrStdout()
				cmds := commands.NewService(pool, c.Commands)
				sent, err := cmds.Create(ctx, org.ID, args[0], commands.New{Name: args[1], Args: raw, TTL: ttl, CreatedBy: "cli"})
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "command %s queued (expires %s)\n", sent.ID, sent.Exp.Format(time.RFC3339))
				if waitFor <= 0 {
					return nil
				}
				got, err := awaitAck(ctx, cmds, org.ID, sent, waitFor)
				if err != nil {
					return err
				}
				return printAck(ctx, out, pins.NewService(pool), org.ID, got)
			})
		},
	}
	send.Flags().Duration("ttl", 0, "how long the command stays valid (default commands.default_ttl)")
	send.Flags().Duration("wait", 10*time.Second, "how long to wait for the ack; 0 only queues the command")

	cmd.AddCommand(send)
	return cmd
}

// awaitAck polls the command until its status leaves pending or d runs out.
// ponytail: polling every 200 ms is fine for one CLI command; LISTEN on an
// ack channel if something ever waits on many.
func awaitAck(ctx context.Context, cmds *commands.Service, orgID string, c commands.Command, d time.Duration) (commands.Command, error) {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return c, fmt.Errorf("no ack within %s; command %s stays pending until %s", d, c.ID, c.Exp.Format(time.RFC3339))
		case <-tick.C:
		}
		got, err := cmds.Get(ctx, orgID, c.ID)
		if err != nil {
			if ctx.Err() != nil {
				continue // the select above reports the timeout
			}
			return c, err
		}
		if got.Status != commands.Pending {
			return got, nil
		}
	}
}

// printAck prints the ack and, for an ok command that names a pin, the pin's
// reported state. Any status but ok is returned as an error.
func printAck(ctx context.Context, out io.Writer, ps *pins.Service, orgID string, c commands.Command) error {
	line := "ack: " + string(c.Status)
	if c.Reason != "" {
		line += " (" + string(c.Reason) + ")"
	}
	if len(c.Result) > 0 {
		line += " result " + string(c.Result)
	}
	fmt.Fprintln(out, line)
	if c.Status != msg.StatusOK {
		return fmt.Errorf("command %s %s", c.ID, c.Status)
	}
	var a struct {
		P *int `json:"p"`
	}
	if json.Unmarshal(c.Args, &a) != nil || a.P == nil {
		return nil
	}
	list, err := ps.List(ctx, orgID, c.DeviceID)
	if err != nil {
		return err
	}
	for _, p := range list {
		if p.Pin == *a.P {
			v := "-"
			if p.ReportedValue != nil {
				v = strconv.Itoa(*p.ReportedValue)
			}
			fmt.Fprintf(out, "pin %d: %s %s (reported)\n", p.Pin, p.ReportedMode, v)
		}
	}
	return nil
}
