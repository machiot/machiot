package panels

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	UnlockTTL = 12 * time.Hour
	MaxFails  = 10
	LockFor   = 15 * time.Minute
)

// ponytail: in memory, one mutex, swept on each failure; a restart forgets lockouts, and it is
type Lockout struct {
	mu    sync.Mutex
	fails map[string]*strike
}

type strike struct {
	n     int
	last  time.Time
	until time.Time
}

func NewLockout() *Lockout { return &Lockout{fails: map[string]*strike{}} }

func (l *Lockout) Take(key string, now time.Time) time.Duration {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s := l.fails[key]; s != nil && now.Before(s.until) {
		return s.until.Sub(now)
	}
	for k, s := range l.fails {
		if now.Sub(s.last) > LockFor && !now.Before(s.until) {
			delete(l.fails, k)
		}
	}
	s := l.fails[key]
	if s == nil {
		s = &strike{}
		l.fails[key] = s
	}
	s.n++
	s.last = now
	if s.n >= MaxFails {
		s.n, s.until = 0, now.Add(LockFor)
	}
	return 0
}

func (l *Lockout) Clear(key string) {
	l.mu.Lock()
	delete(l.fails, key)
	l.mu.Unlock()
}

func UnlockCookie(sh Shared, now time.Time) string {
	exp := now.Add(UnlockTTL).Unix()
	return fmt.Sprintf("%d.%s", exp, unlockMAC(sh, exp))
}

func Unlocked(sh Shared, cookie string, now time.Time) bool {
	if sh.PwHash == "" {
		return false
	}
	exp, mac, ok := strings.Cut(cookie, ".")
	n, err := strconv.ParseInt(exp, 10, 64)
	if !ok || err != nil || now.Unix() >= n {
		return false
	}
	return hmac.Equal([]byte(mac), []byte(unlockMAC(sh, n)))
}

func unlockMAC(sh Shared, exp int64) string {
	m := hmac.New(sha256.New, []byte(sh.PwHash))
	fmt.Fprintf(m, "%s|%d|%d", sh.ID, sh.Epoch, exp)
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}
