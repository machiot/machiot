package orgs

import (
	"context"
	"testing"

	"github.com/machiot/machiot/server/internal/store/storetest"
)

func TestEnsureDefaultCreatesOnceAndIsStable(t *testing.T) {
	ctx := context.Background()
	pool := storetest.New(t)
	first, err := EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.ID) != 26 {
		t.Fatalf("id %q is not a ULID", first.ID)
	}
	second, err := EnsureDefault(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("second call returned %s, want %s", second.ID, first.ID)
	}
	var n int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM orgs").Scan(&n); err != nil || n != 1 {
		t.Fatalf("orgs rows = %d (err %v), want 1", n, err)
	}
}
