package roothelper

import (
	"context"
	"testing"
	"time"
)

func TestDrainWaitsForHeldWorkAndRefusesNew(t *testing.T) {
	srv := NewServer(Options{})
	release, ok := srv.Hold()
	if !ok {
		t.Fatal("Hold refused on an idle server")
	}

	short, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := srv.Drain(short); err == nil {
		t.Fatal("Drain returned while work was held")
	}
	// A drain that gave up lets work in again.
	other, ok := srv.Hold()
	if !ok {
		t.Fatal("Hold refused after a drain that timed out")
	}
	other()
	other() // a second release does nothing

	done := make(chan error, 1)
	go func() { done <- srv.Drain(context.Background()) }()
	select {
	case err := <-done:
		t.Fatalf("Drain returned (%v) while work was held", err)
	case <-time.After(2 * drainPoll):
	}
	release()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Drain did not return after the release")
	}
	if _, ok := srv.Hold(); ok {
		t.Fatal("Hold accepted while draining")
	}
}
