package action

import (
	"bytes"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
)

type wakeCall struct {
	mac   string
	iface string
}

type fakeWakeSender struct {
	calls []wakeCall
	err   error
}

func (f *fakeWakeSender) Wake(mac string, iface string) error {
	f.calls = append(f.calls, wakeCall{mac: mac, iface: iface})
	return f.err
}

type fakePowerController struct {
	calls       []string
	rebootErr   error
	shutdownErr error
}

func (f *fakePowerController) Reboot() error {
	f.calls = append(f.calls, "reboot")
	return f.rebootErr
}

func (f *fakePowerController) Shutdown() error {
	f.calls = append(f.calls, "shutdown")
	return f.shutdownErr
}

func newTestLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, nil)), &buf
}

func TestParseWOLValidVariants(t *testing.T) {
	wake := &fakeWakeSender{}
	power := &fakePowerController{}
	logger, _ := newTestLogger()

	d, err := Parse([]string{
		"TOPIC1 WOL aa:bb:cc:dd:ee:ff",
		"TOPIC2 WOL aa-bb-cc-dd-ee-ff eth0",
		"  TOPIC3   WOL   01:23:45:67:89:ab   Ethernet 2  ",
	}, Config{
		WakeSender:      wake,
		PowerController: power,
		Logger:          logger,
		GOOS:            "linux",
	})
	if err != nil {
		t.Fatalf("Parse returned unexpected error: %v", err)
	}

	wantTopics := []string{"TOPIC1", "TOPIC2", "TOPIC3"}
	if got := d.Topics(); !reflect.DeepEqual(got, wantTopics) {
		t.Fatalf("Topics() = %v, want %v", got, wantTopics)
	}

	for _, topic := range wantTopics {
		if err := d.Dispatch(topic); err != nil {
			t.Fatalf("Dispatch(%q) returned unexpected error: %v", topic, err)
		}
	}

	wantCalls := []wakeCall{
		{mac: "aa:bb:cc:dd:ee:ff", iface: ""},
		{mac: "aa-bb-cc-dd-ee-ff", iface: "eth0"},
		{mac: "01:23:45:67:89:ab", iface: "Ethernet 2"},
	}
	if !reflect.DeepEqual(wake.calls, wantCalls) {
		t.Fatalf("wake.calls = %+v, want %+v", wake.calls, wantCalls)
	}
}

func TestParseWOLInvalidDoesNotPanic(t *testing.T) {
	cases := []struct {
		name    string
		actions []string
	}{
		{"empty slice", nil},
		{"empty string", []string{""}},
		{"whitespace only", []string{"   "}},
		{"topic only", []string{"TOPIC1"}},
		{"wol missing mac", []string{"TOPIC1 WOL"}},
		{"wol invalid mac", []string{"TOPIC1 WOL not-a-mac"}},
		{"wol short mac", []string{"TOPIC1 WOL aa:bb:cc"}},
		{"unknown command", []string{"TOPIC1 FOO"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Parse(tc.actions, Config{
				WakeSender:      &fakeWakeSender{},
				PowerController: &fakePowerController{},
				GOOS:            "windows",
			})
			if err == nil {
				t.Fatalf("expected error for actions %q, got nil", tc.actions)
			}
		})
	}
}

func TestParseWindowsPlatformFailFast(t *testing.T) {
	t.Run("windows accepts and dispatches", func(t *testing.T) {
		power := &fakePowerController{}
		d, err := Parse([]string{
			"T_REBOOT WIN_REBOOT",
			"T_SHUTDOWN WIN_SHUTDOWN",
		}, Config{
			WakeSender:      &fakeWakeSender{},
			PowerController: power,
			GOOS:            "windows",
		})
		if err != nil {
			t.Fatalf("Parse returned unexpected error: %v", err)
		}
		if err := d.Dispatch("T_REBOOT"); err != nil {
			t.Fatalf("Dispatch(T_REBOOT) failed: %v", err)
		}
		if err := d.Dispatch("T_SHUTDOWN"); err != nil {
			t.Fatalf("Dispatch(T_SHUTDOWN) failed: %v", err)
		}
		want := []string{"reboot", "shutdown"}
		if !reflect.DeepEqual(power.calls, want) {
			t.Fatalf("power.calls = %v, want %v", power.calls, want)
		}
	})

	t.Run("linux rejects at parse time", func(t *testing.T) {
		for _, raw := range []string{"T WIN_REBOOT", "T WIN_SHUTDOWN"} {
			if _, err := Parse([]string{raw}, Config{
				WakeSender:      &fakeWakeSender{},
				PowerController: &fakePowerController{},
				GOOS:            "linux",
			}); err == nil {
				t.Fatalf("expected error on linux for %q", raw)
			}
		}
	})

	t.Run("rejects extra arguments", func(t *testing.T) {
		for _, raw := range []string{"T WIN_REBOOT extra", "T WIN_SHUTDOWN now"} {
			if _, err := Parse([]string{raw}, Config{
				WakeSender:      &fakeWakeSender{},
				PowerController: &fakePowerController{},
				GOOS:            "windows",
			}); err == nil {
				t.Fatalf("expected error for extra args in %q", raw)
			}
		}
	})
}

func TestParseFailFastOnAnyInvalidAction(t *testing.T) {
	_, err := Parse([]string{
		"T1 WOL aa:bb:cc:dd:ee:ff",
		"T2 WOL",
	}, Config{
		WakeSender:      &fakeWakeSender{},
		PowerController: &fakePowerController{},
		GOOS:            "windows",
	})
	if err == nil {
		t.Fatal("expected Parse to fail fast when any action is invalid")
	}
}

func TestDispatchMultiActionFanOutAndErrorIsolation(t *testing.T) {
	wakeErr := errors.New("udp failed")
	wake := &fakeWakeSender{err: wakeErr}
	power := &fakePowerController{}
	logger, logs := newTestLogger()

	d, err := Parse([]string{
		"T1 WOL aa:bb:cc:dd:ee:ff",
		"T1 WIN_REBOOT",
		"T2 WIN_SHUTDOWN",
	}, Config{
		WakeSender:      wake,
		PowerController: power,
		Logger:          logger,
		GOOS:            "windows",
	})
	if err != nil {
		t.Fatalf("Parse returned unexpected error: %v", err)
	}

	wantTopics := []string{"T1", "T2"}
	if got := d.Topics(); !reflect.DeepEqual(got, wantTopics) {
		t.Fatalf("Topics() = %v, want %v", got, wantTopics)
	}

	err = d.Dispatch("T1")
	if !errors.Is(err, wakeErr) {
		t.Fatalf("Dispatch(T1) err = %v, want %v", err, wakeErr)
	}
	if len(wake.calls) != 1 {
		t.Fatalf("expected wake to be called once, got %d", len(wake.calls))
	}
	if !reflect.DeepEqual(power.calls, []string{"reboot"}) {
		t.Fatalf("expected reboot to run despite wake failure, got %v", power.calls)
	}
	if !strings.Contains(logs.String(), "exec failed") {
		t.Fatalf("expected exec failed log, got %s", logs.String())
	}

	if err := d.Dispatch("UNKNOWN"); err != nil {
		t.Fatalf("Dispatch(UNKNOWN) returned unexpected error: %v", err)
	}
}
