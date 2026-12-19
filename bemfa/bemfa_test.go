package main

import (
	"context"
	"io"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"yvvw/my-packages/bemfa/internal/action"
	"yvvw/my-packages/bemfa/internal/session"
)

type fakeCLIBroker struct {
	mu               sync.Mutex
	connectCalls     []session.ConnectOptions
	subscribedTopics []string
	unsubCalls       [][]string
	disconnectCount  int
	handlers         map[string]session.MessageHandler
}

func newFakeCLIBroker() *fakeCLIBroker {
	return &fakeCLIBroker{
		handlers: make(map[string]session.MessageHandler),
	}
}

func (f *fakeCLIBroker) Connect(_ context.Context, opts session.ConnectOptions) error {
	f.mu.Lock()
	f.connectCalls = append(f.connectCalls, opts)
	f.mu.Unlock()
	if opts.OnConnect != nil {
		opts.OnConnect()
	}
	return nil
}

func (f *fakeCLIBroker) Subscribe(_ context.Context, topic string, handler session.MessageHandler) error {
	f.mu.Lock()
	f.subscribedTopics = append(f.subscribedTopics, topic)
	f.handlers[topic] = handler
	f.mu.Unlock()
	return nil
}

func (f *fakeCLIBroker) Unsubscribe(_ context.Context, topics ...string) error {
	copied := append([]string(nil), topics...)
	f.mu.Lock()
	f.unsubCalls = append(f.unsubCalls, copied)
	f.mu.Unlock()
	return nil
}

func (f *fakeCLIBroker) Disconnect(_ time.Duration) {
	f.mu.Lock()
	f.disconnectCount++
	f.mu.Unlock()
}

func (f *fakeCLIBroker) deliver(topic string) {
	f.mu.Lock()
	h := f.handlers[topic]
	f.mu.Unlock()
	if h != nil {
		h(session.Message{Topic: topic})
	}
}

func (f *fakeCLIBroker) waitForSubs(t *testing.T, want int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		f.mu.Lock()
		n := len(f.subscribedTopics)
		f.mu.Unlock()
		if n >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d subscriptions", want)
}

type wakeCall struct {
	mac   string
	iface string
}

type fakeCLIWakeSender struct {
	mu    sync.Mutex
	calls []wakeCall
}

func (f *fakeCLIWakeSender) Wake(mac string, iface string) error {
	f.mu.Lock()
	f.calls = append(f.calls, wakeCall{mac: mac, iface: iface})
	f.mu.Unlock()
	return nil
}

type fakeCLIPowerController struct{}

func (f *fakeCLIPowerController) Reboot() error   { return nil }
func (f *fakeCLIPowerController) Shutdown() error { return nil }

func newDiscardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestCLIRootPersistentFlagsWorkBeforeAndAfterSubcommand(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantServer string
		wantToken  string
	}{
		{
			name:       "before subcommand",
			args:       []string{"-S", "tcp://custom:1883", "-T", "root-tok", "subscribe", "-A", "T1 WOL 01:23:45:67:89:ab"},
			wantServer: "tcp://custom:1883",
			wantToken:  "root-tok",
		},
		{
			name:       "after subcommand",
			args:       []string{"subscribe", "-S", "tcp://sub:1883", "-T", "sub-tok", "-A", "T1 WOL 01:23:45:67:89:ab"},
			wantServer: "tcp://sub:1883",
			wantToken:  "sub-tok",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			broker := newFakeCLIBroker()
			var capturedCfg session.Config

			cmd := newRootCmd(cliDeps{
				newSession: func(cfg session.Config) *session.Session {
					capturedCfg = cfg
					cfg.Broker = broker
					cfg.ConnectTimeout = 50 * time.Millisecond
					cfg.OpTimeout = 50 * time.Millisecond
					cfg.QuiesceTimeout = 10 * time.Millisecond
					return session.New(cfg)
				},
				actionCfg: action.Config{
					WakeSender:      &fakeCLIWakeSender{},
					PowerController: &fakeCLIPowerController{},
					GOOS:            "windows",
				},
				logger: newDiscardLogger(),
			})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)

			ctx, cancel := context.WithCancel(context.Background())
			errCh := make(chan error, 1)
			go func() {
				errCh <- cmd.ExecuteContext(ctx)
			}()

			broker.waitForSubs(t, 1)
			cancel()

			if err := <-errCh; err != nil {
				t.Fatalf("ExecuteContext returned unexpected error: %v", err)
			}
			if capturedCfg.Server != tc.wantServer {
				t.Fatalf("Server = %q, want %q", capturedCfg.Server, tc.wantServer)
			}
			if capturedCfg.Token != tc.wantToken {
				t.Fatalf("Token = %q, want %q", capturedCfg.Token, tc.wantToken)
			}
		})
	}
}

func TestCLISubscribeActionArrayPreservesCommasAndDispatches(t *testing.T) {
	broker := newFakeCLIBroker()
	wake := &fakeCLIWakeSender{}

	cmd := newRootCmd(cliDeps{
		newSession: func(cfg session.Config) *session.Session {
			cfg.Broker = broker
			cfg.OpTimeout = 50 * time.Millisecond
			cfg.QuiesceTimeout = 10 * time.Millisecond
			return session.New(cfg)
		},
		actionCfg: action.Config{
			WakeSender:      wake,
			PowerController: &fakeCLIPowerController{},
			GOOS:            "windows",
		},
		logger: newDiscardLogger(),
	})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{
		"subscribe", "-T", "tok",
		"-A", "T1 WOL 01:23:45:67:89:ab Ethernet, 2",
	})

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() {
		errCh <- cmd.ExecuteContext(ctx)
	}()

	broker.waitForSubs(t, 1)
	broker.deliver("T1")
	cancel()

	if err := <-errCh; err != nil {
		t.Fatalf("ExecuteContext returned unexpected error: %v", err)
	}

	wake.mu.Lock()
	got := append([]wakeCall(nil), wake.calls...)
	wake.mu.Unlock()
	want := []wakeCall{{mac: "01:23:45:67:89:ab", iface: "Ethernet, 2"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("wake.calls = %+v, want %+v", got, want)
	}
}

func TestCLIUnsubscribeFlagsAndExecution(t *testing.T) {
	broker := newFakeCLIBroker()

	cmd := newRootCmd(cliDeps{
		newSession: func(cfg session.Config) *session.Session {
			cfg.Broker = broker
			cfg.ConnectTimeout = 50 * time.Millisecond
			cfg.OpTimeout = 50 * time.Millisecond
			cfg.QuiesceTimeout = 10 * time.Millisecond
			return session.New(cfg)
		},
		logger: newDiscardLogger(),
	})
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetArgs([]string{"-T", "tok", "unsubscribe", "--topics", "t1,t2", "--times", "3"})

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("ExecuteContext returned unexpected error: %v", err)
	}

	broker.mu.Lock()
	defer broker.mu.Unlock()

	if len(broker.connectCalls) != 1 || broker.connectCalls[0].Token != "tok" || broker.connectCalls[0].Retry {
		t.Fatalf("unexpected connectCalls: %+v", broker.connectCalls)
	}
	if len(broker.unsubCalls) != 3 {
		t.Fatalf("len(unsubCalls) = %d, want 3", len(broker.unsubCalls))
	}
	wantTopics := []string{"t1", "t2"}
	for i, call := range broker.unsubCalls {
		if !reflect.DeepEqual(call, wantTopics) {
			t.Fatalf("unsubCalls[%d] = %v, want %v", i, call, wantTopics)
		}
	}
	if broker.disconnectCount != 1 {
		t.Fatalf("disconnectCount = %d, want 1", broker.disconnectCount)
	}
}

func TestCLIValidationErrors(t *testing.T) {
	cases := []struct {
		name string
		args []string
	}{
		{"subscribe missing token", []string{"subscribe", "-A", "T1 WOL 01:23:45:67:89:ab"}},
		{"unsubscribe missing token", []string{"unsubscribe", "--topics", "t1"}},
		{"subscribe empty server", []string{"-S", "", "-T", "tok", "subscribe", "-A", "T1 WOL 01:23:45:67:89:ab"}},
		{"subscribe missing action", []string{"-T", "tok", "subscribe"}},
		{"subscribe invalid action", []string{"-T", "tok", "subscribe", "-A", "T1 WOL"}},
		{"unsubscribe missing topics", []string{"-T", "tok", "unsubscribe"}},
		{"unsubscribe zero times", []string{"-T", "tok", "unsubscribe", "--topics", "t1", "--times", "0"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newRootCmd(cliDeps{
				newSession: func(cfg session.Config) *session.Session {
					cfg.Broker = newFakeCLIBroker()
					return session.New(cfg)
				},
				actionCfg: action.Config{
					WakeSender:      &fakeCLIWakeSender{},
					PowerController: &fakeCLIPowerController{},
					GOOS:            "windows",
				},
				logger: newDiscardLogger(),
			})
			cmd.SetOut(io.Discard)
			cmd.SetErr(io.Discard)
			cmd.SetArgs(tc.args)

			if err := cmd.ExecuteContext(context.Background()); err == nil {
				t.Fatalf("expected error for args %v, got nil", tc.args)
			}
		})
	}
}
