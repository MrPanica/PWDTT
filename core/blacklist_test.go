package core

import (
	"testing"
	"time"
)

func TestTurnBlacklist_RecordFailureAndUnban(t *testing.T) {
	bl := NewTurnBlacklist(100 * time.Millisecond)

	addr := "192.0.2.1:3478"

	// 1-я и 2-я попытка не должны банить при threshold = 3
	if bl.RecordFailure(addr, 3) {
		t.Fatalf("RecordFailure(1) returned true, expected false")
	}
	if bl.IsBanned(addr) {
		t.Fatalf("address should not be banned after 1 failure")
	}

	if bl.RecordFailure(addr, 3) {
		t.Fatalf("RecordFailure(2) returned true, expected false")
	}
	if bl.IsBanned(addr) {
		t.Fatalf("address should not be banned after 2 failures")
	}

	// 3-я попытка должна забанить адрес
	if !bl.RecordFailure(addr, 3) {
		t.Fatalf("RecordFailure(3) returned false, expected true")
	}
	if !bl.IsBanned(addr) {
		t.Fatalf("address should be banned after 3 failures")
	}

	// Unban должен снять бан немедленно
	bl.Unban(addr)
	if bl.IsBanned(addr) {
		t.Fatalf("address should not be banned after Unban")
	}

	// Последующая 1-я ошибка не должна банить (счётчик сбросился)
	if bl.RecordFailure(addr, 3) {
		t.Fatalf("RecordFailure after Unban returned true, expected false")
	}
}

func TestTurnBlacklist_TTL(t *testing.T) {
	bl := NewTurnBlacklist(20 * time.Millisecond)
	addr := "192.0.2.2:3478"

	bl.Ban(addr)
	if !bl.IsBanned(addr) {
		t.Fatalf("expected addr to be banned")
	}

	time.Sleep(30 * time.Millisecond)
	if bl.IsBanned(addr) {
		t.Fatalf("expected addr to be unbanned after TTL")
	}
}
