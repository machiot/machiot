package live

import (
	"sync"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/msg"
)

const (
	TypePresence  = "presence"
	TypePins      = "pins"
	TypeCommand   = "command"
	TypeTelemetry = "telemetry"
	TypeStats     = "stats"
	TypeAlert     = "alert"
	TypeOTA       = "ota"
	TypeLoop      = "loop"
	TypeDeploy    = "deploy"
	TypePanel     = "panel"
	TypeDevice    = "device"
)

type Event struct {
	Type     string `json:"type"`
	DeviceID string `json:"device_id"`
	Data     any    `json:"data,omitempty"`
}

type Presence struct {
	Online bool `json:"online"`
}

type CommandStatus struct {
	ID     string     `json:"id"`
	Status msg.Status `json:"status"`
	Reason msg.Reason `json:"reason,omitempty"`
}

type LoopStatus struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state"`
	R     string `json:"r,omitempty"`
}

type Deploy struct {
	ID      string `json:"id"`
	Stage   string `json:"stage"`
	Version string `json:"version"`
	Error   string `json:"error,omitempty"`
}

type Telemetry struct {
	TS     int64              `json:"ts"`
	Values map[string]float64 `json:"values"`
}

const Buffer = 64

// ponytail: in process, so events reach only this process's subscribers; one global
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan Event]map[string]bool
}

func NewHub() *Hub { return &Hub{subs: map[string]map[chan Event]map[string]bool{}} }

func (h *Hub) Subscribe(orgID string) (<-chan Event, func()) { return h.Follow(orgID) }

func (h *Hub) Follow(orgID string, deviceIDs ...string) (<-chan Event, func()) {
	ch := make(chan Event, Buffer)
	var follow map[string]bool
	if len(deviceIDs) > 0 {
		follow = make(map[string]bool, len(deviceIDs))
		for _, d := range deviceIDs {
			follow[d] = true
		}
	}
	h.mu.Lock()
	if h.subs[orgID] == nil {
		h.subs[orgID] = map[chan Event]map[string]bool{}
	}
	h.subs[orgID][ch] = follow
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		h.drop(orgID, ch)
		h.mu.Unlock()
	}
}

func (h *Hub) Publish(orgID string, e Event) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	bulky := e.Type == TypeTelemetry || e.Type == TypeStats
	for ch, followed := range h.subs[orgID] {
		if bulky && !followed[e.DeviceID] {
			continue
		}
		select {
		case ch <- e:
		default:
			h.drop(orgID, ch)
		}
	}
}

func (h *Hub) drop(orgID string, ch chan Event) {
	if _, ok := h.subs[orgID][ch]; !ok {
		return
	}
	delete(h.subs[orgID], ch)
	if len(h.subs[orgID]) == 0 {
		delete(h.subs, orgID)
	}
	close(ch)
}

var Module = fx.Module("live", fx.Provide(NewHub))
