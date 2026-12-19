package session

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type fakeBroker struct {
	mu sync.Mutex

	connectFn     func(ctx context.Context, opts ConnectOptions) error
	subscribeFn   func(ctx context.Context, topic string, handler MessageHandler) error
	unsubscribeFn func(ctx context.Context, topics ...string) error

	connectCalls     []ConnectOptions
	subscribedTopics []string
	unsubCalls       [][]string
	disconnectCount  int
	handlers         map[string]MessageHandler
	lastOpts         ConnectOptions
}

func newFakeBroker() *fakeBroker {
	return &fakeBroker{
		handlers: make(map[string]MessageHandler),
	}
}

func (f *fakeBroker) Connect(ctx context.Context, opts ConnectOptions) error {
	f.mu.Lock()
	f.connectCalls = append(f.connectCalls, opts)
	f.lastOpts = opts
	fn := f.connectFn
	f.mu.Unlock()

	if fn != nil {
		return fn(ctx, opts)
	}
	if opts.OnConnect != nil {
		opts.OnConnect()
	}
	return nil
}

func (f *fakeBroker) Subscribe(ctx context.Context, topic string, handler MessageHandler) error {
	f.mu.Lock()
	fn := f.subscribeFn
	f.mu.Unlock()

	if fn != nil {
		if err := fn(ctx, topic, handler); err != nil {
			return err
		}
	}

	f.mu.Lock()
	f.subscribedTopics = append(f.subscribedTopics, topic)
	f.handlers[topic] = handler
	f.mu.Unlock()
	return nil
}

func (f *fakeBroker) Unsubscribe(ctx context.Context, topics ...string) error {
	copied := append([]string(nil), topics...)
	f.mu.Lock()
	f.unsubCalls = append(f.unsubCalls, copied)
	fn := f.unsubscribeFn
	f.mu.Unlock()

	if fn != nil {
		return fn(ctx, copied...)
	}
	return nil
}

func (f *fakeBroker) Disconnect(_ time.Duration) {
	f.mu.Lock()
	f.disconnectCount++
	f.mu.Unlock()
}

func (f *fakeBroker) deliver(topic string, payload []byte) {
	f.mu.Lock()
	h := f.handlers[topic]
	f.mu.Unlock()
	if h != nil {
		h(Message{Topic: topic, Payload: payload})
	}
}

func (f *fakeBroker) triggerReconnect(lostErr error) {
	f.mu.Lock()
	opts := f.lastOpts
	f.mu.Unlock()

	if opts.OnConnectionLost != nil {
		opts.OnConnectionLost(lostErr)
	}
	if opts.OnReconnecting != nil {
		opts.OnReconnecting()
	}
	if opts.OnConnect != nil {
		opts.OnConnect()
	}
}

func newTestLogger() (*slog.Logger, *syncBuffer) {
	buf := &syncBuffer{}
	logger := slog.New(slog.NewTextHandler(buf, nil))
	return logger, buf
}

func newTestSession(broker Broker, logger *slog.Logger, token string) *Session {
	return New(Config{
		Server:         "tcp://example.invalid:9501",
		Token:          token,
		Broker:         broker,
		Logger:         logger,
		ConnectTimeout: 50 * time.Millisecond,
		OpTimeout:      50 * time.Millisecond,
		QuiesceTimeout: 10 * time.Millisecond,
	})
}

func TestSessionSubscribeDeduplicatesAndDispatches(t *testing.T) {
	const secret = "super-secret-token"
	fb := newFakeBroker()
	logger, logs := newTestLogger()
	s := newTestSession(fb, logger, secret)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var (
		mu       sync.Mutex
		received []string
		wg       sync.WaitGroup
	)
	wg.Add(4)

	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Subscribe(ctx, []string{"t1", "t2", "t1"}, func(msg Message) {
			mu.Lock()
			received = append(received, msg.Topic+":"+string(msg.Payload))
			mu.Unlock()
			wg.Done()
		})
	}()

	// Wait for initial subscriptions to be registered.
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		n := len(fb.subscribedTopics)
		fb.mu.Unlock()
		if n == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	fb.mu.Lock()
	gotTopics := append([]string(nil), fb.subscribedTopics...)
	connectRetry := len(fb.connectCalls) == 1 && fb.connectCalls[0].Retry
	fb.mu.Unlock()

	if !connectRetry {
		t.Fatalf("expected Connect with Retry=true, got %+v", fb.connectCalls)
	}
	wantTopics := []string{"t1", "t2"}
	if !reflect.DeepEqual(gotTopics, wantTopics) {
		t.Fatalf("subscribed topics = %v, want %v", gotTopics, wantTopics)
	}

	for _, msg := range []struct{ topic, payload string }{
		{"t1", "a"},
		{"t2", "b"},
		{"t1", "c"},
		{"t2", "d"},
	} {
		go fb.deliver(msg.topic, []byte(msg.payload))
	}

	wg.Wait()
	cancel()

	if err := <-errCh; err != nil {
		t.Fatalf("Subscribe returned unexpected error: %v", err)
	}

	fb.mu.Lock()
	unsubCalls := append([][]string(nil), fb.unsubCalls...)
	disconnects := fb.disconnectCount
	fb.mu.Unlock()

	if len(unsubCalls) != 1 || !reflect.DeepEqual(unsubCalls[0], wantTopics) {
		t.Fatalf("unsubCalls = %v, want [%v]", unsubCalls, wantTopics)
	}
	if disconnects != 1 {
		t.Fatalf("disconnectCount = %d, want 1", disconnects)
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("secret token leaked in logs: %s", logs.String())
	}
	mu.Lock()
	if len(received) != 4 {
		t.Fatalf("received %d messages, want 4", len(received))
	}
	mu.Unlock()
}

func TestSessionSubscribeReconnectResubscribes(t *testing.T) {
	fb := newFakeBroker()
	logger, logs := newTestLogger()
	s := newTestSession(fb, logger, "tok")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan Message, 2)
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Subscribe(ctx, []string{"t1", "t2"}, func(msg Message) {
			got <- msg
		})
	}()

	waitForSubs := func(want int) {
		t.Helper()
		deadline := time.Now().Add(time.Second)
		for time.Now().Before(deadline) {
			fb.mu.Lock()
			n := len(fb.subscribedTopics)
			fb.mu.Unlock()
			if n >= want {
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d subscribe calls", want)
	}

	waitForSubs(2)
	fb.triggerReconnect(errors.New("eof"))
	waitForSubs(4)

	fb.deliver("t2", []byte("after-reconnect"))
	select {
	case msg := <-got:
		if msg.Topic != "t2" || string(msg.Payload) != "after-reconnect" {
			t.Fatalf("got unexpected message %+v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for post-reconnect message")
	}

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("Subscribe returned unexpected error: %v", err)
	}

	fb.mu.Lock()
	want := []string{"t1", "t2", "t1", "t2"}
	gotSubs := append([]string(nil), fb.subscribedTopics...)
	fb.mu.Unlock()
	if !reflect.DeepEqual(gotSubs, want) {
		t.Fatalf("subscribedTopics = %v, want %v", gotSubs, want)
	}
	if !strings.Contains(logs.String(), "connection lost") || !strings.Contains(logs.String(), "reconnecting") {
		t.Fatalf("expected reconnect logs, got %s", logs.String())
	}
}

func TestSessionSubscribeTopicFailureDoesNotAbortSession(t *testing.T) {
	fb := newFakeBroker()
	fb.subscribeFn = func(_ context.Context, topic string, _ MessageHandler) error {
		if topic == "bad" {
			return errors.New("subscribe denied")
		}
		return nil
	}

	logger, logs := newTestLogger()
	s := newTestSession(fb, logger, "tok")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	got := make(chan Message, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Subscribe(ctx, []string{"bad", "good"}, func(msg Message) {
			got <- msg
		})
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		n := len(fb.subscribedTopics)
		fb.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	fb.deliver("good", []byte("ok"))
	select {
	case msg := <-got:
		if msg.Topic != "good" {
			t.Fatalf("got topic %q, want good", msg.Topic)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for message on healthy topic")
	}

	cancel()
	if err := <-errCh; err != nil {
		t.Fatalf("Subscribe returned unexpected error: %v", err)
	}
	if !strings.Contains(logs.String(), "subscribe failed") {
		t.Fatalf("expected subscribe failure log, got %s", logs.String())
	}
}

func TestSessionSubscribeCancelDuringInitialConnectRetry(t *testing.T) {
	fb := newFakeBroker()
	fb.connectFn = func(ctx context.Context, _ ConnectOptions) error {
		<-ctx.Done()
		return ctx.Err()
	}

	logger, _ := newTestLogger()
	s := newTestSession(fb, logger, "tok")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Subscribe(ctx, []string{"t1"}, func(Message) {})
	}()

	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil on cancel during retry, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Subscribe did not return promptly after cancel")
	}

	fb.mu.Lock()
	unsubs := len(fb.unsubCalls)
	fb.mu.Unlock()
	if unsubs != 0 {
		t.Fatalf("expected no unsubscribe calls when never connected, got %d", unsubs)
	}
}

func TestSessionSubscribeShutdownUnsubscribeTimeoutStillDisconnects(t *testing.T) {
	fb := newFakeBroker()
	fb.unsubscribeFn = func(ctx context.Context, _ ...string) error {
		<-ctx.Done()
		return ctx.Err()
	}

	logger, logs := newTestLogger()
	s := newTestSession(fb, logger, "tok")

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- s.Subscribe(ctx, []string{"t1"}, func(Message) {})
	}()

	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		fb.mu.Lock()
		n := len(fb.subscribedTopics)
		fb.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil {
			t.Fatalf("expected nil on shutdown unsubscribe timeout, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Subscribe did not return after unsubscribe timeout")
	}

	fb.mu.Lock()
	disconnects := fb.disconnectCount
	fb.mu.Unlock()
	if disconnects != 1 {
		t.Fatalf("disconnectCount = %d, want 1", disconnects)
	}
	if !strings.Contains(logs.String(), "unsubscribe failed") {
		t.Fatalf("expected unsubscribe timeout warning in logs, got %s", logs.String())
	}
}

func TestSessionSubscribeValidation(t *testing.T) {
	s := newTestSession(newFakeBroker(), slog.Default(), "tok")
	if err := s.Subscribe(context.Background(), nil, func(Message) {}); err == nil {
		t.Fatal("expected error for empty topics")
	}
	if err := s.Subscribe(context.Background(), []string{"t1"}, nil); err == nil {
		t.Fatal("expected error for nil handler")
	}
}

func TestSessionUnsubscribeSuccessAndDisconnects(t *testing.T) {
	const secret = "another-secret-token"
	fb := newFakeBroker()
	logger, logs := newTestLogger()
	s := newTestSession(fb, logger, secret)

	if err := s.Unsubscribe(context.Background(), []string{"t1", "t2", "t1"}, 3); err != nil {
		t.Fatalf("Unsubscribe returned unexpected error: %v", err)
	}

	fb.mu.Lock()
	defer fb.mu.Unlock()

	if len(fb.connectCalls) != 1 || fb.connectCalls[0].Retry {
		t.Fatalf("expected single Connect with Retry=false, got %+v", fb.connectCalls)
	}
	if len(fb.unsubCalls) != 3 {
		t.Fatalf("len(unsubCalls) = %d, want 3", len(fb.unsubCalls))
	}
	wantTopics := []string{"t1", "t2"}
	for i, call := range fb.unsubCalls {
		if !reflect.DeepEqual(call, wantTopics) {
			t.Fatalf("unsubCalls[%d] = %v, want %v", i, call, wantTopics)
		}
	}
	if fb.disconnectCount != 1 {
		t.Fatalf("disconnectCount = %d, want 1", fb.disconnectCount)
	}
	if strings.Contains(logs.String(), secret) {
		t.Fatalf("secret token leaked in logs: %s", logs.String())
	}
}

func TestSessionUnsubscribeConnectTimeoutReturnsError(t *testing.T) {
	fb := newFakeBroker()
	fb.connectFn = func(ctx context.Context, _ ConnectOptions) error {
		<-ctx.Done()
		return ctx.Err()
	}

	logger, _ := newTestLogger()
	s := newTestSession(fb, logger, "tok")

	err := s.Unsubscribe(context.Background(), []string{"t1"}, 1)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}

	fb.mu.Lock()
	unsubs := len(fb.unsubCalls)
	fb.mu.Unlock()
	if unsubs != 0 {
		t.Fatalf("expected no unsubscribe calls on connect timeout, got %d", unsubs)
	}
}

func TestSessionUnsubscribeErrorStillDisconnects(t *testing.T) {
	fb := newFakeBroker()
	var attempts int
	fb.unsubscribeFn = func(_ context.Context, _ ...string) error {
		attempts++
		if attempts == 2 {
			return errors.New("broker error")
		}
		return nil
	}

	logger, _ := newTestLogger()
	s := newTestSession(fb, logger, "tok")

	err := s.Unsubscribe(context.Background(), []string{"t1"}, 3)
	if err == nil {
		t.Fatal("expected error from Unsubscribe")
	}

	fb.mu.Lock()
	unsubs := len(fb.unsubCalls)
	disconnects := fb.disconnectCount
	fb.mu.Unlock()
	if unsubs != 2 {
		t.Fatalf("len(unsubCalls) = %d, want 2 (stop on failure)", unsubs)
	}
	if disconnects != 1 {
		t.Fatalf("disconnectCount = %d, want 1", disconnects)
	}
}

func TestSessionUnsubscribeValidation(t *testing.T) {
	s := newTestSession(newFakeBroker(), slog.Default(), "tok")
	if err := s.Unsubscribe(context.Background(), nil, 1); err == nil {
		t.Fatal("expected error for empty topics")
	}
	if err := s.Unsubscribe(context.Background(), []string{"t1"}, 0); err == nil {
		t.Fatal("expected error for times == 0")
	}
}
