// Package live fans out an organisation's device events to its open live
// sockets (GET /api/v1/live).
package live

import (
	"sync"

	"go.uber.org/fx"

	"github.com/machiot/machiot/server/internal/msg"
)

// Event types. The frontend maps each to a query cache update.
const (
	TypePresence  = "presence"  // Data: Presence
	TypePins      = "pins"      // no Data: refetch GET /api/v1/devices/{id}/pins
	TypeCommand   = "command"   // Data: CommandStatus
	TypeTelemetry = "telemetry" // Data: Telemetry; only to followers
	TypeStats     = "stats"     // Data: Telemetry, as for TypeTelemetry; only to followers
	TypeAlert     = "alert"     // Data: alerts.Alert; to every subscriber
	TypeOTA       = "ota"       // Data: ota.Job; to every subscriber
	TypeLoop      = "loop"      // Data: LoopStatus; to every subscriber
	TypeDeploy    = "deploy"    // Data: Deploy; to every subscriber
	TypePanel     = "panel"     // Data: panels.Event {id, op}; to every subscriber
	TypeDevice    = "device"    // no Data: refetch the device and the list (a rename); to every subscriber
)

// Event is one change to a device of the organisation. It carries IDs and
// statuses, never secrets.
type Event struct {
	Type     string `json:"type"`
	DeviceID string `json:"device_id"`
	Data     any    `json:"data,omitempty"`
}

// Presence is the Data of a presence event.
type Presence struct {
	Online bool `json:"online"`
}

// CommandStatus is the Data of a command event.
type CommandStatus struct {
	ID     string     `json:"id"`
	Status msg.Status `json:"status"`
	Reason msg.Reason `json:"reason,omitempty"`
}

// LoopStatus is a device's reported loop: at hello, on a fault and on the ack of
// loop.run or loop.stop.
type LoopStatus struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state"` // run, stop, fault or legacy
	R     string `json:"r,omitempty"`
}

// Deploy is a deploy's stage change. The build log is read with GET .../deploy.
type Deploy struct {
	ID      string `json:"id"`
	Stage   string `json:"stage"`
	Version string `json:"version"`
	Error   string `json:"error,omitempty"`
}

// Telemetry is the Data of a telemetry event: one stored message.
type Telemetry struct {
	TS     int64              `json:"ts"`
	Values map[string]float64 `json:"values"`
}

// Buffer is how many events a subscriber may fall behind before it is dropped.
const Buffer = 64

// Hub delivers events to the subscribers of one organisation. Safe for
// concurrent use.
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[chan Event]map[string]bool // subscriber -> followed device IDs (nil for none)
}

func NewHub() *Hub { return &Hub{subs: map[string]map[chan Event]map[string]bool{}} }

// Subscribe returns a channel of orgID's events and a function that ends the
// subscription and closes the channel. Bulky events (telemetry, stats) are
// left out; Follow adds one device's. The channel is also closed if the
// subscriber falls Buffer events behind.
func (h *Hub) Subscribe(orgID string) (<-chan Event, func()) { return h.Follow(orgID) }

// Follow is Subscribe plus the bulky events of deviceIDs.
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

// Publish sends e to every subscriber of orgID without blocking. A nil Hub
// publishes nothing.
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
			h.drop(orgID, ch) // too slow: it reconnects and refetches
		}
	}
}

// drop removes and closes ch if it is still subscribed. The caller holds mu.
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

// Module provides the process's one *Hub.
var Module = fx.Module("live", fx.Provide(NewHub))
