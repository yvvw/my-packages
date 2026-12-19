package session

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"
)

func startHangingTCPServer(t *testing.T) string {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}

	var (
		mu    sync.Mutex
		conns []net.Conn
		wg    sync.WaitGroup
	)
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			mu.Lock()
			conns = append(conns, conn)
			mu.Unlock()
		}
	}()

	t.Cleanup(func() {
		_ = ln.Close()
		mu.Lock()
		for _, c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})

	return "tcp://" + ln.Addr().String()
}

func TestPahoBrokerConnectTimeout(t *testing.T) {
	addr := startHangingTCPServer(t)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()

	start := time.Now()
	err := NewPahoBroker().Connect(ctx, ConnectOptions{
		Server: addr,
		Token:  "test-client",
		Retry:  false,
	})
	elapsed := time.Since(start)

	if err == nil {
		t.Fatal("expected connect error on hanging broker, got nil")
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("connect timeout took too long: %v", elapsed)
	}
}

func TestPahoBrokerConnectRetryCancel(t *testing.T) {
	addr := startHangingTCPServer(t)

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()

	start := time.Now()
	err := NewPahoBroker().Connect(ctx, ConnectOptions{
		Server:        addr,
		Token:         "test-client-retry",
		Retry:         true,
		RetryInterval: 50 * time.Millisecond,
	})
	elapsed := time.Since(start)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if elapsed >= 2*time.Second {
		t.Fatalf("connect retry cancel took too long: %v", elapsed)
	}
}
