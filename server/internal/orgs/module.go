package orgs

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/fx"
)

// Module provides the default organisation and forces its creation at start
// (Fx constructors are lazy).
var Module = fx.Module("orgs", fx.Provide(func(pool *pgxpool.Pool) (Default, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return EnsureDefault(ctx, pool)
}), fx.Invoke(func(Default) {}))
