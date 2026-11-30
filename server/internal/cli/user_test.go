package cli

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store"
	"github.com/machiot/machiot/server/internal/store/storetest"
	"github.com/machiot/machiot/server/internal/users"
)

// runIn is run with stdin; a strings.Reader is never a terminal, so
// readPassword takes the piped path.
func runIn(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	root := NewRoot()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

const cliPW = "correct horse battery staple"

func TestUserAdd(t *testing.T) {
	url := storetest.URL(t)
	devEnv(t, url)

	out, err := runIn(t, cliPW+"\n", "user", "add", "--email", "owner@example.com", "--role", "owner")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !regexp.MustCompile(`^user [0-9A-Z]{26} added: owner@example\.com \(owner\)\n$`).MatchString(out) {
		t.Fatalf("output %q", out)
	}

	// Default role, CRLF line ending, and a last line with no newline.
	if out, err := runIn(t, cliPW+"\r\n", "user", "add", "--email", "viewer@example.com"); err != nil || !strings.HasSuffix(out, "(viewer)\n") {
		t.Fatalf("viewer: err=%v out=%q", err, out)
	}
	if out, err := runIn(t, cliPW, "user", "add", "--email", "op@example.com", "--role", "operator"); err != nil {
		t.Fatalf("operator: %v\n%s", err, out)
	}

	// The stored password is the line without its line ending.
	pool, err := store.Open(context.Background(), url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	svc := users.NewService(pool, time.Hour)
	for _, email := range []string{"owner@example.com", "viewer@example.com", "op@example.com"} {
		if _, err := svc.Authenticate(context.Background(), email, cliPW); err != nil {
			t.Fatalf("authenticate %s: %v", email, err)
		}
	}

	for _, tc := range []struct {
		name, stdin, email, role string
		want                     error
	}{
		{"second owner", cliPW + "\n", "other@example.com", "owner", users.ErrOwnerExists},
		{"email taken", cliPW + "\n", "OWNER@example.com", "viewer", users.ErrEmailTaken},
		{"weak password", "abc123xyz\n", "weak@example.com", "viewer", users.ErrWeakPassword},
		{"bad role", cliPW + "\n", "root@example.com", "root", users.ErrInvalidRole},
	} {
		out, err := runIn(t, tc.stdin, "user", "add", "--email", tc.email, "--role", tc.role)
		if !errors.Is(err, tc.want) {
			t.Errorf("%s: err=%v, want %v", tc.name, err, tc.want)
		}
		if pw := strings.TrimSpace(tc.stdin); strings.Contains(out, pw) || (err != nil && strings.Contains(err.Error(), pw)) {
			t.Errorf("%s: password in output %q", tc.name, out)
		}
	}

	if _, err := runIn(t, "", "user", "add", "--email", "empty@example.com"); err == nil || !strings.Contains(err.Error(), "no password on stdin") {
		t.Fatalf("empty stdin: %v", err)
	}
	if _, err := runIn(t, cliPW+"\n", "user", "add"); err == nil || !strings.Contains(err.Error(), "email") {
		t.Fatalf("missing --email: %v", err)
	}
}

func TestUserAddRecordsEvent(t *testing.T) {
	url := storetest.URL(t)
	devEnv(t, url)
	if out, err := runIn(t, cliPW+"\n", "user", "add", "--email", "event@example.com"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	ctx := context.Background()
	pool, err := store.Open(ctx, url, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	org, err := orgs.EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	evs, err := audit.New(pool, slog.New(slog.DiscardHandler)).List(ctx, org.ID, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range evs {
		if e.Kind == audit.UserAdded {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("user_added events: %d, want 1 (%+v)", n, evs)
	}
}

func TestUserReset2FA(t *testing.T) {
	devEnv(t, storetest.URL(t))
	if _, err := runIn(t, cliPW+"\n", "user", "add", "--email", "a@example.com"); err != nil {
		t.Fatal(err)
	}
	out, err := runIn(t, "", "user", "reset-2fa", "--email", "A@example.com")
	if err != nil || !strings.Contains(out, "2FA reset for user ") || !strings.Contains(out, "a@example.com") {
		t.Fatalf("reset-2fa: %q, %v", out, err)
	}
	if _, err := runIn(t, "", "user", "reset-2fa", "--email", "nobody@example.com"); !errors.Is(err, users.ErrNoUser) {
		t.Fatalf("unknown email: %v, want ErrNoUser", err)
	}
	if _, err := runIn(t, "", "user", "reset-2fa"); err == nil {
		t.Fatal("missing --email: no error")
	}
}
