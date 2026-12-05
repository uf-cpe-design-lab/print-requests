package portal

import (
	"fmt"
	"testing"
	"time"
)

func TestTheLimiterCountsPerKeyInAWindow(t *testing.T) {
	l := newLimiter()

	for i := range 3 {
		if !l.allow("a", 3, time.Hour) {
			t.Fatalf("hit %d was refused", i)
		}
	}

	if l.allow("a", 3, time.Hour) {
		t.Fatal("the fourth hit in the window was allowed")
	}

	if !l.allow("b", 3, time.Hour) {
		t.Fatal("another key shares the count")
	}

	// Hits older than the window no longer count.
	l.hits["a"] = []time.Time{time.Now().Add(-2 * time.Hour), time.Now().Add(-2 * time.Hour), time.Now().Add(-2 * time.Hour)}

	if !l.allow("a", 3, time.Hour) || len(l.hits["a"]) != 1 {
		t.Fatalf("old hits still count: %v", l.hits["a"])
	}
}

func TestTheLimiterForgetsIdleKeysWhenFull(t *testing.T) {
	l := newLimiter()
	old := time.Now().Add(-2 * time.Hour)

	for i := range maxKeys - 1 {
		l.hits[fmt.Sprint("idle-", i)] = []time.Time{old}
	}

	l.hits["busy"] = []time.Time{time.Now()}
	l.hits["empty"] = nil

	if !l.allow("new", 5, time.Minute) {
		t.Fatal("a new key was refused")
	}

	if _, ok := l.hits["idle-0"]; ok || len(l.hits) != 2 {
		t.Fatalf("%d keys are kept, want busy and new", len(l.hits))
	}

	if _, ok := l.hits["busy"]; !ok {
		t.Fatal("a key in use was forgotten")
	}
}
