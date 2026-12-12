package alerts

import "go.uber.org/fx"

var Module = fx.Module("alerts", fx.Provide(NewService))
