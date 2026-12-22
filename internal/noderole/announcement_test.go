package noderole

import (
	"errors"
	"fmt"
	"testing"
)

func TestApplyHubAnnouncementTermRules(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	// Initial announcement at term 2 for hub-1 is accepted and persisted.
	st, err := store.ApplyHubAnnouncement(2, "hub-1", []string{"10.0.0.1:7443"})
	if err != nil {
		t.Fatalf("term 2 hub-1: %v", err)
	}
	if st.Term != 2 || st.ActiveHubID != "hub-1" || len(st.Hubs) != 1 || st.Hubs[0].Address != "10.0.0.1:7443" {
		t.Fatalf("unexpected state: %+v", st)
	}

	// Lower term is refused without changing state.
	if _, err := store.ApplyHubAnnouncement(1, "hub-2", []string{"10.0.0.2:7443"}); !errors.Is(err, ErrStaleTerm) {
		t.Fatalf("lower term: got %v, want ErrStaleTerm", err)
	}
	after, _, _ := store.Load()
	if after.Term != 2 || after.ActiveHubID != "hub-1" {
		t.Fatalf("state mutated on lower term: %+v", after)
	}

	// Equal term with another hub_id is refused without changing state.
	if _, err := store.ApplyHubAnnouncement(2, "hub-2", []string{"10.0.0.2:7443"}); !errors.Is(err, ErrTermConflict) {
		t.Fatalf("equal term other hub: got %v, want ErrTermConflict", err)
	}
	after, _, _ = store.Load()
	if after.Term != 2 || after.ActiveHubID != "hub-1" || after.Hubs[0].Address != "10.0.0.1:7443" {
		t.Fatalf("state mutated on equal term other hub: %+v", after)
	}

	// Replayed announcement at the same term is refused without changing state.
	if _, err := store.ApplyHubAnnouncement(2, "hub-1", []string{"10.0.0.1:7443"}); !errors.Is(err, ErrStaleTerm) {
		t.Fatalf("equal term same hub: got %v, want ErrStaleTerm", err)
	}
	after, _, _ = store.Load()
	if after.Term != 2 || after.ActiveHubID != "hub-1" {
		t.Fatalf("state mutated on replay: %+v", after)
	}

	// Higher term for hub-2 is accepted and switches active hub.
	st, err = store.ApplyHubAnnouncement(3, "hub-2", []string{"10.0.0.2:7443"})
	if err != nil {
		t.Fatalf("higher term: %v", err)
	}
	if st.Term != 3 || st.ActiveHubID != "hub-2" || st.Hubs[0].ID != "hub-2" || st.Hubs[0].Address != "10.0.0.2:7443" {
		t.Fatalf("unexpected state after switch: %+v", st)
	}
}

func TestApplyRevocationsBoundedCap(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)

	var batch []RevokedDelegation
	for i := range MaxRevokedDelegations {
		batch = append(batch, RevokedDelegation{
			SerialHex: fmt.Sprintf("serial-%03d", i),
			Term:      uint64(i + 1),
		})
	}
	added, err := store.ApplyRevocations(batch)
	if err != nil {
		t.Fatalf("ApplyRevocations at cap: %v", err)
	}
	if added != MaxRevokedDelegations {
		t.Fatalf("added = %d, want %d", added, MaxRevokedDelegations)
	}
	if !store.IsDelegationRevoked("serial-000") {
		t.Fatal("expected serial-000 to be revoked")
	}

	// Adding one more over the cap must be refused without mutating state.
	_, err = store.ApplyRevocations([]RevokedDelegation{{SerialHex: "serial-overflow", Term: 999}})
	if !errors.Is(err, ErrRevocationCap) {
		t.Fatalf("overflow: got %v, want ErrRevocationCap", err)
	}
	if store.IsDelegationRevoked("serial-overflow") {
		t.Fatal("overflow revocation must not be stored")
	}
}
