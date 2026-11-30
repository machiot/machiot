package users

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/machiot/machiot/server/internal/orgs"
	"github.com/machiot/machiot/server/internal/store/storetest"
)

const pw = "correct horse battery"

func TestPasswordHash(t *testing.T) {
	h1, err := HashPassword(pw)
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := HashPassword(pw)
	if h1 == h2 {
		t.Fatal("two hashes of one password must differ (random salt)")
	}
	if !strings.HasPrefix(h1, "$argon2id$v=19$m=19456,t=2,p=1$") {
		t.Fatalf("hash %q is not an argon2id PHC string", h1)
	}
	if ok, err := VerifyPassword(h1, pw); !ok || err != nil {
		t.Fatalf("right password: ok=%v err=%v", ok, err)
	}
	if ok, err := VerifyPassword(h1, pw+"x"); ok || err != nil {
		t.Fatalf("wrong password: ok=%v err=%v", ok, err)
	}
	for _, bad := range []string{"", "x", "$argon2i$v=19$m=1,t=1,p=1$AAAA$AAAA", "$argon2id$v=19$m=a,t=1,p=1$AAAA$AAAA"} {
		if _, err := VerifyPassword(bad, pw); err == nil {
			t.Errorf("malformed hash %q accepted", bad)
		}
	}
}

func TestVerifyRejectsOversizedParams(t *testing.T) {
	// Parameters past the caps are refused before any hashing: this would
	// otherwise allocate 1 GiB of argon2 memory.
	for _, bad := range []string{
		"$argon2id$v=19$m=1048576,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=19456,t=11,p=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=19456,t=2,p=17$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=19456,t=2,p=1$AAAAAAAAAAAAAAAAAAAAAA$" + strings.Repeat("A", 100),
	} {
		if _, err := VerifyPassword(bad, pw); !errors.Is(err, errBadHash) {
			t.Errorf("oversized hash %.60q: err = %v, want errBadHash", bad, err)
		}
	}
}

func TestRoles(t *testing.T) {
	if !Owner.AtLeast(Admin) || !Admin.AtLeast(Operator) || !Operator.AtLeast(Viewer) || !Viewer.AtLeast(Viewer) {
		t.Fatal("rank order must be owner > admin > operator > viewer")
	}
	if Viewer.AtLeast(Operator) || Operator.AtLeast(Admin) || Role("root").AtLeast(Viewer) || Owner.AtLeast(Role("")) {
		t.Fatal("lower or unknown roles must not pass")
	}
	if r, err := ParseRole("operator"); r != Operator || err != nil {
		t.Fatalf("ParseRole(operator) = %q, %v", r, err)
	}
	if _, err := ParseRole("root"); !errors.Is(err, ErrInvalidRole) {
		t.Fatalf("ParseRole(root) = %v, want ErrInvalidRole", err)
	}
}

// testService returns a service on a fresh database and the default org ID.
func testService(t *testing.T) (*Service, string) {
	t.Helper()
	pool := storetest.New(t)
	org, err := orgs.EnsureDefault(context.Background(), pool)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(pool, time.Hour), org.ID
}

func TestAddAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	s, org := testService(t)

	u, err := s.Add(ctx, org, " Ada@Example.com ", pw, Owner)
	if err != nil {
		t.Fatal(err)
	}
	if u.ID == "" || u.Email != "Ada@Example.com" || u.Role != Owner || u.OrgID != org {
		t.Fatalf("Add returned %+v", u)
	}

	cases := []struct {
		name, email, pass string
		role              Role
		want              error
	}{
		{"email taken, other case", "ada@example.com", pw, Viewer, ErrEmailTaken},
		{"second owner", "bob@example.com", pw, Owner, ErrOwnerExists},
		{"short password", "bob@example.com", "short", Viewer, ErrWeakPassword},
		{"bad email", "not-an-email", pw, Viewer, ErrInvalidEmail},
		{"bad role", "bob@example.com", pw, Role("root"), ErrInvalidRole},
	}
	for _, c := range cases {
		if _, err := s.Add(ctx, org, c.email, c.pass, c.role); !errors.Is(err, c.want) {
			t.Errorf("%s: err = %v, want %v", c.name, err, c.want)
		}
	}

	got, err := s.Authenticate(ctx, "ADA@example.com", pw)
	if err != nil || got.ID != u.ID || got.Role != Owner {
		t.Fatalf("Authenticate: %+v, %v", got, err)
	}
	if _, err := s.Authenticate(ctx, "ada@example.com", "wrong password!"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := s.Authenticate(ctx, "nobody@example.com", pw); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown email: %v", err)
	}
}
