package sim

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/machiot/machiot/server/internal/msg"
)

// rebootDelay stands for the device's reboot. It also keeps the ota.start
// ack ahead of the next hello on the server.
const rebootDelay = 200 * time.Millisecond

type otaJob struct {
	URL    string `json:"url"`
	Ver    string `json:"ver"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// queueOTA hands an accepted ota.start to the ota loop. The caller holds mu.
func (s *Sim) queueOTA(e msg.Envelope, ack msg.Ack) {
	c, err := msg.Body[msg.Cmd](e)
	if err != nil || c.N != "ota.start" || ack.S != msg.StatusOK {
		return
	}
	var j otaJob
	if err := json.Unmarshal(c.A, &j); err != nil {
		return // devicemodel already checked the arguments
	}
	select {
	case s.otaReq <- j:
	default: // devicemodel answers busy while an update runs
	}
}

func (s *Sim) ota(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-s.otaReq:
			if err := s.download(ctx, j); err != nil {
				s.log.Warn("ota: download failed; staying on the running image", "err", err)
				s.mu.Lock()
				// ponytail: a failed download resets the whole device model, so pins are lost; keep them if a test needs that.
				s.dev = newDevice(s.o) // clears the busy flag, like a firmware abort
				s.mu.Unlock()
				continue
			}
			s.reboot(ctx, j.Ver)
		}
	}
}

func (s *Sim) download(ctx context.Context, j otaJob) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, j.URL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Device "+s.o.DeviceID+":"+s.o.Secret)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("status %d", res.StatusCode)
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(res.Body, j.Size+1))
	if err != nil {
		return err
	}
	if n != j.Size || hex.EncodeToString(h.Sum(nil)) != j.SHA256 {
		return errors.New("size or sha256 mismatch")
	}
	return nil
}

// reboot comes back as a freshly booted device running ver, or the old
// version with OTARollback, as if the new image never checked in.
func (s *Sim) reboot(ctx context.Context, ver string) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(rebootDelay):
	}
	s.link.Lock()
	defer s.link.Unlock()
	if s.up {
		s.stop()
		s.up = false
	}
	s.mu.Lock()
	s.dev = newDevice(s.o)
	if !s.o.OTARollback {
		s.fw = ver
	}
	s.reset = "ota"
	s.booted = time.Now()
	from := s.fw
	s.mu.Unlock()
	s.log.Info("ota: rebooted", "fw", from, "rolled_back", s.o.OTARollback)
	s.relinkLocked(ctx)
}
