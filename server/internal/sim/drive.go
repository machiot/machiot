package sim

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
)

// ponytail: fixed; the task.loop.period config is ignored. Read it when a test needs another period.
const ScanEvery = 50 * time.Millisecond

func (s *Sim) scan(ctx context.Context) {
	t := time.NewTicker(ScanEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.mu.Lock()
		r, ok := s.dev.Scan(uint32(time.Since(s.booted).Milliseconds()))
		if ok && s.ready {
			for _, e := range r.Events {
				n := e.Node
				s.sendLocked(uplink(msg.TypeEvent, msg.Event{K: "loop", N: &n, V: int(e.V)}))
			}
		}
		s.mu.Unlock()
	}
}

func (s *Sim) SetInput(p, v int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dev.SetInput(p, v) && s.ready {
		s.sendLocked(uplink(msg.TypeEvent, msg.Event{P: p, V: v, K: "change"}))
	}
}

func (s *Sim) drive(ctx context.Context, p int, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	v := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		v = 1 - v
		s.SetInput(p, v)
	}
}

func ParseDrive(spec string) (map[int]time.Duration, error) {
	out := map[int]time.Duration{}
	if spec == "" {
		return out, nil
	}
	for _, part := range strings.Split(spec, ",") {
		p, d, ok := strings.Cut(part, "=")
		pin, perr := strconv.Atoi(p)
		every, derr := time.ParseDuration(d)
		if !ok || perr != nil || derr != nil || pin < 0 || every <= 0 {
			return nil, fmt.Errorf("sim: drive %q: want pin=duration, e.g. 4=2s", part)
		}
		out[pin] = every
	}
	return out, nil
}
