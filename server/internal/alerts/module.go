package alerts

import "go.uber.org/fx"

// Module provides *Service.
var Module = fx.Module("alerts", fx.Provide(NewService))
