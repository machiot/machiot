package mqtt

import (
	"context"
	"log/slog"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/config"
	"github.com/machiot/machiot/server/internal/devices"
	"github.com/machiot/machiot/server/internal/msg"
	"github.com/machiot/machiot/server/internal/transport"
)

// Module starts the broker with the application when transport.mqtt.enabled.
var Module = fx.Module("mqtt", fx.Invoke(register))

func register(lc fx.Lifecycle, cfg config.Config, devs *devices.Service, gw transport.Gateway, log *slog.Logger) {
	if !cfg.Transport.MQTT.Enabled {
		return
	}
	var b *Broker
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			var err error
			b, err = New(Options{
				Config:  cfg,
				Auth:    devs.Authenticate,
				Gateway: gw,
				Codec:   msg.JSONCodec{MaxBytes: cfg.Limits.MaxEnvelopeBytes},
				Log:     log,
			})
			if err != nil {
				return err
			}
			log.Info("mqtt listening", "tls", b.TLSAddr(), "plain", b.PlainAddr())
			return nil
		},
		// Every live session's Disconnect reaches the gateway before Close returns.
		OnStop: func(context.Context) error { return b.Close() },
	})
}
