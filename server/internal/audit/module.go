package audit

import "go.uber.org/fx"

// Module provides the security event log.
var Module = fx.Module("audit", fx.Provide(New))
