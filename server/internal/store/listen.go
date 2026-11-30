package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Listen subscribes to a Postgres notification channel on a dedicated
// connection and calls fn, one at a time, for every notification until ctx
// ends. It returns once LISTEN is active. If the connection fails it
// reconnects every second; notifications sent meanwhile are lost, so callers
// need a periodic sweep as well. wait blocks until the loop has stopped.
func Listen(ctx context.Context, pool *pgxpool.Pool, channel string, fn func(payload string)) (wait func(), err error) {
	conn, err := listenConn(ctx, pool, channel)
	if err != nil {
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			n, err := conn.WaitForNotification(ctx)
			if err == nil {
				fn(n.Payload)
				continue
			}
			conn.Close(context.Background())
			for {
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				if conn, err = listenConn(ctx, pool, channel); err == nil {
					break
				}
			}
		}
	}()
	return func() { <-done }, nil
}

// listenConn takes a connection out of the pool for good (a listening
// connection must not be reused for queries) and runs LISTEN on it.
func listenConn(ctx context.Context, pool *pgxpool.Pool, channel string) (*pgx.Conn, error) {
	pc, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: listen: %w", err)
	}
	conn := pc.Hijack()
	if _, err := conn.Exec(ctx, "LISTEN "+pgx.Identifier{channel}.Sanitize()); err != nil {
		conn.Close(context.Background())
		return nil, fmt.Errorf("store: listen %s: %w", channel, err)
	}
	return conn, nil
}
