package action

import (
	"errors"
	"fmt"
	"log/slog"
	"runtime"
	"strings"
	"unicode"

	"github.com/sabhiram/go-wol/wol"
)

const (
	CommandWOL             = "WOL"
	CommandWindowsReboot   = "WIN_REBOOT"
	CommandWindowsShutdown = "WIN_SHUTDOWN"
)

// WakeSender sends Wake-on-LAN magic packets for a target MAC and optional interface name.
type WakeSender interface {
	Wake(mac string, iface string) error
}

// PowerController executes host power actions.
type PowerController interface {
	Reboot() error
	Shutdown() error
}

// Config configures action parsing and execution dependencies.
type Config struct {
	WakeSender      WakeSender
	PowerController PowerController
	Logger          *slog.Logger
	GOOS            string
}

type entry struct {
	topic   string
	command string
	mac     string
	iface   string
}

// Dispatcher owns validated action bindings and dispatches inbound topics to their actions.
type Dispatcher struct {
	topics  []string
	byTopic map[string][]entry
	wake    WakeSender
	power   PowerController
	logger  *slog.Logger
}

// Parse validates every raw action fail-fast and builds a topic Dispatcher.
func Parse(rawActions []string, cfg Config) (*Dispatcher, error) {
	if len(rawActions) == 0 {
		return nil, errors.New("actions cannot be empty")
	}

	logger := cfg.Logger
	if logger == nil {
		logger = slog.Default()
	}

	wake := cfg.WakeSender
	if wake == nil {
		wake = NewWOLSender(logger)
	}

	power := cfg.PowerController
	if power == nil {
		power = NewWindowsPowerController()
	}

	goos := cfg.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}

	var topics []string
	byTopic := make(map[string][]entry)

	for _, raw := range rawActions {
		e, err := parseAction(raw, goos)
		if err != nil {
			return nil, err
		}
		if _, exists := byTopic[e.topic]; !exists {
			topics = append(topics, e.topic)
		}
		byTopic[e.topic] = append(byTopic[e.topic], e)
	}

	return &Dispatcher{
		topics:  topics,
		byTopic: byTopic,
		wake:    wake,
		power:   power,
		logger:  logger,
	}, nil
}

// Topics returns a deduplicated copy of subscribed topics in first-seen order.
func (d *Dispatcher) Topics() []string {
	out := make([]string, len(d.topics))
	copy(out, d.topics)
	return out
}

// Dispatch runs every action bound to topic, logging and joining any execution errors.
func (d *Dispatcher) Dispatch(topic string) error {
	var errs []error
	for _, e := range d.byTopic[topic] {
		var err error
		switch e.command {
		case CommandWOL:
			err = d.wake.Wake(e.mac, e.iface)
		case CommandWindowsReboot:
			err = d.power.Reboot()
		case CommandWindowsShutdown:
			err = d.power.Shutdown()
		}
		if err != nil {
			d.logger.Error("exec failed", "topic", topic, "command", e.command, "err", err)
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func parseAction(raw string, goos string) (entry, error) {
	topic, rest := nextToken(raw)
	cmd, rest := nextToken(rest)
	if topic == "" || cmd == "" {
		return entry{}, fmt.Errorf("invalid action %q: must have topic and command", raw)
	}

	switch cmd {
	case CommandWOL:
		mac, rest := nextToken(rest)
		if mac == "" {
			return entry{}, fmt.Errorf("invalid wol action %q: expected [topic WOL mac_address [broadcast_interface]]", raw)
		}
		if _, err := wol.New(mac); err != nil {
			return entry{}, fmt.Errorf("invalid wol mac %q: %w", mac, err)
		}
		iface := strings.TrimSpace(rest)
		return entry{
			topic:   topic,
			command: cmd,
			mac:     mac,
			iface:   iface,
		}, nil

	case CommandWindowsReboot, CommandWindowsShutdown:
		if strings.TrimSpace(rest) != "" {
			return entry{}, fmt.Errorf("invalid %s action %q: unexpected extra arguments", cmd, raw)
		}
		if goos != "windows" {
			return entry{}, fmt.Errorf("%s is only supported on windows (current OS: %s)", cmd, goos)
		}
		return entry{
			topic:   topic,
			command: cmd,
		}, nil

	default:
		return entry{}, fmt.Errorf("unknown command %q", cmd)
	}
}

func nextToken(s string) (token string, rest string) {
	trimmed := strings.TrimLeftFunc(s, unicode.IsSpace)
	if trimmed == "" {
		return "", ""
	}
	idx := strings.IndexFunc(trimmed, unicode.IsSpace)
	if idx == -1 {
		return trimmed, ""
	}
	return trimmed[:idx], trimmed[idx:]
}
