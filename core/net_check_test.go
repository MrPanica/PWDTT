package core

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"
)

func TestCheckTargetsConnectivity_Success(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_ = c.Close()
		}
	}()

	if err := checkTargetsConnectivity(context.Background(), []string{"127.0.0.1:1", ln.Addr().String()}, time.Second); err != nil {
		t.Fatalf("expected connectivity check to succeed when one target listens, got %v", err)
	}
}

func TestCheckTargetsConnectivity_AllUnreachable(t *testing.T) {
	// Closed local ports fail immediately with connection refused
	ln1, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr1 := ln1.Addr().String()
	_ = ln1.Close()

	err = checkTargetsConnectivity(context.Background(), []string{addr1}, 500*time.Millisecond)
	if !errors.Is(err, errNoInternet) {
		t.Fatalf("expected errNoInternet, got %v", err)
	}
}
