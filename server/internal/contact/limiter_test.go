package contact

import (
	"testing"
	"time"
)

func TestLimiterWindow(t *testing.T) {
	l := NewLimiter()
	for i := 0; i < 3; i++ {
		if !l.Allow("k", 3, time.Minute) {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if l.Allow("k", 3, time.Minute) {
		t.Fatal("fourth request should be rejected")
	}
	if !l.Allow("other", 1, time.Minute) {
		t.Fatal("different key should have its own window")
	}
}
