package action

import (
	"bytes"
	"errors"
	"net"
	"testing"
	"time"
)

func TestWOLSenderLoopbackMagicPacket(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen udp4: %v", err)
	}
	defer func() {
		_ = pc.Close()
	}()

	logger, _ := newTestLogger()
	sender := &WOLSender{
		targetAddr:  pc.LocalAddr().String(),
		lookupIface: systemInterfaceAddrs,
		logger:      logger,
	}

	if err := sender.Wake("01:23:45:67:89:ab", ""); err != nil {
		t.Fatalf("Wake returned unexpected error: %v", err)
	}

	if err := pc.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatalf("SetReadDeadline: %v", err)
	}

	buf := make([]byte, 256)
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatalf("ReadFrom: %v", err)
	}
	if n != magicPacketSize {
		t.Fatalf("received %d bytes, want %d", n, magicPacketSize)
	}

	packet := buf[:n]
	wantPrefix := bytes.Repeat([]byte{0xff}, 6)
	if !bytes.Equal(packet[:6], wantPrefix) {
		t.Fatalf("packet header = %x, want %x", packet[:6], wantPrefix)
	}

	wantMAC := []byte{0x01, 0x23, 0x45, 0x67, 0x89, 0xab}
	for i := range 16 {
		start := 6 + i*6
		if !bytes.Equal(packet[start:start+6], wantMAC) {
			t.Fatalf("packet repeat %d = %x, want %x", i, packet[start:start+6], wantMAC)
		}
	}
}

func TestWOLSenderInvalidMAC(t *testing.T) {
	logger, _ := newTestLogger()
	sender := &WOLSender{
		targetAddr:  "127.0.0.1:9",
		lookupIface: systemInterfaceAddrs,
		logger:      logger,
	}

	if err := sender.Wake("invalid-mac", ""); err == nil {
		t.Fatal("expected error for invalid MAC, got nil")
	}
}

func TestWOLSenderInterfaceLookupError(t *testing.T) {
	lookupErr := errors.New("no such interface")
	logger, _ := newTestLogger()
	sender := &WOLSender{
		targetAddr: "127.0.0.1:9",
		lookupIface: func(string) ([]net.Addr, error) {
			return nil, lookupErr
		},
		logger: logger,
	}

	err := sender.Wake("01:23:45:67:89:ab", "missing0")
	if !errors.Is(err, lookupErr) {
		t.Fatalf("err = %v, want %v", err, lookupErr)
	}
}

func TestSelectIPv4Addr(t *testing.T) {
	mustIPNet := func(cidr string) *net.IPNet {
		t.Helper()
		ip, ipNet, err := net.ParseCIDR(cidr)
		if err != nil {
			t.Fatalf("ParseCIDR(%q): %v", cidr, err)
		}
		ipNet.IP = ip
		return ipNet
	}

	cases := []struct {
		name    string
		addrs   []net.Addr
		wantIP  string
		wantErr bool
	}{
		{
			name: "skips loopback and ipv6",
			addrs: []net.Addr{
				mustIPNet("127.0.0.1/8"),
				mustIPNet("::1/128"),
				mustIPNet("fe80::1/64"),
				mustIPNet("192.168.1.42/24"),
			},
			wantIP: "192.168.1.42",
		},
		{
			name: "ipv6 only",
			addrs: []net.Addr{
				mustIPNet("::1/128"),
				mustIPNet("fe80::1/64"),
			},
			wantErr: true,
		},
		{
			name: "loopback only",
			addrs: []net.Addr{
				mustIPNet("127.0.0.1/8"),
			},
			wantErr: true,
		},
		{
			name:    "empty",
			addrs:   nil,
			wantErr: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectIPv4Addr("eth0", tc.addrs)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.IP.String() != tc.wantIP {
				t.Fatalf("got IP %s, want %s", got.IP, tc.wantIP)
			}
		})
	}
}
