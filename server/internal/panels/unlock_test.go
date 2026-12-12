package panels

import (
	"testing"
	"time"
)

func TestLockoutMinutes(t *testing.T) {
	l := NewLockout()
	now := time.Now()
	for range MaxFails {
		l.Take("k", now)
	}
	if w := l.Take("k", now.Add(14*time.Minute+30*time.Second)); w != 30*time.Second {
		t.Fatalf("wait = %v", w)
	}
	if l.Take("other", now) != 0 {
		t.Fatal("lockout leaked to another key")
	}
	if l.Take("k", now.Add(LockFor)) != 0 {
		t.Fatal("lockout outlived its window")
	}
	l.Clear("k")
	if _, ok := l.fails["k"]; ok {
		t.Fatal("clear kept the entry")
	}
}

func TestLockoutSuccessClears(t *testing.T) {
	l := NewLockout()
	now := time.Now()
	for range MaxFails - 1 {
		l.Take("k", now)
	}
	l.Clear("k")
	for range MaxFails - 1 {
		if l.Take("k", now) != 0 {
			t.Fatal("count survived a success")
		}
	}
}

func TestUnlockCookie(t *testing.T) {
	sh := Shared{ID: "p", Epoch: 1, PwHash: "hash"}
	now := time.Now()
	c := UnlockCookie(sh, now)
	if !Unlocked(sh, c, now) {
		t.Fatal("fresh cookie refused")
	}
	if Unlocked(sh, c, now.Add(UnlockTTL)) {
		t.Fatal("expired cookie accepted")
	}
	sh.Epoch++
	if Unlocked(sh, c, now) {
		t.Fatal("cookie survived a new epoch")
	}
}
