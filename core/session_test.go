package core

import (
	"errors"
	"testing"
	"time"
)

func TestIsQuotaError(t *testing.T) {
	if isQuotaError(nil) {
		t.Fatal("nil error must not be quota error")
	}
	if isQuotaError(errors.New("timeout")) {
		t.Fatal("generic timeout must not be quota error")
	}
	if !isQuotaError(errors.New("Allocate error response (error 486: Allocation Quota Reached)")) {
		t.Fatal("486 Allocation Quota Reached must be detected as quota error")
	}
}

func TestIsWorkerStalled(t *testing.T) {
	now := time.Now()
	old := now.Add(-livenessTimeout - time.Second).UnixNano()
	recent := now.Add(-5 * time.Second).UnixNano()

	// Idle worker (no unacked sends) must not be killed
	if isWorkerStalled(0, 10, now) {
		t.Fatal("idle worker with firstUnackedNano=0 must not stall")
	}
	// Too few unacked packets (e.g. stray one-way UDP) must not trigger stall
	if isWorkerStalled(old, minUnackedSendsForDead-1, now) {
		t.Fatal("fewer than minUnackedSendsForDead packets must not stall")
	}
	// Active traffic within livenessTimeout must not trigger stall
	if isWorkerStalled(recent, minUnackedSendsForDead, now) {
		t.Fatal("recent send within livenessTimeout must not stall")
	}
	// Active traffic >= minUnackedSendsForDead and >= livenessTimeout without reply must trigger stall
	if !isWorkerStalled(old, minUnackedSendsForDead, now) {
		t.Fatal("unanswered active traffic past livenessTimeout must trigger stall")
	}
}
