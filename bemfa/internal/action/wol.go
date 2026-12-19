package action

import (
	"fmt"
	"log/slog"
	"net"

	"github.com/sabhiram/go-wol/wol"
)

const (
	defaultWOLBroadcastAddr = "255.255.255.255:9"
	magicPacketSize         = 102
)

type ifaceAddrsFunc func(name string) ([]net.Addr, error)

// WOLSender broadcasts Wake-on-LAN magic packets over UDP.
type WOLSender struct {
	targetAddr  string
	lookupIface ifaceAddrsFunc
	logger      *slog.Logger
}

// NewWOLSender returns a WakeSender targeting UDP broadcast address 255.255.255.255:9.
func NewWOLSender(logger *slog.Logger) *WOLSender {
	if logger == nil {
		logger = slog.Default()
	}
	return &WOLSender{
		targetAddr:  defaultWOLBroadcastAddr,
		lookupIface: systemInterfaceAddrs,
		logger:      logger,
	}
}

func (w *WOLSender) Wake(mac string, iface string) error {
	var laddr *net.UDPAddr
	if iface != "" {
		addrs, err := w.lookupIface(iface)
		if err != nil {
			return err
		}
		laddr, err = selectIPv4Addr(iface, addrs)
		if err != nil {
			return err
		}
	}

	raddr, err := net.ResolveUDPAddr("udp", w.targetAddr)
	if err != nil {
		return err
	}

	mp, err := wol.New(mac)
	if err != nil {
		return err
	}

	bs, err := mp.Marshal()
	if err != nil {
		return err
	}

	conn, err := net.DialUDP("udp", laddr, raddr)
	if err != nil {
		return err
	}
	defer func() {
		_ = conn.Close()
	}()

	n, err := conn.Write(bs)
	if err == nil && n != magicPacketSize {
		err = fmt.Errorf("magic packet sent was %d bytes (expected %d bytes sent)", n, magicPacketSize)
	}
	if err != nil {
		return err
	}

	w.logger.Info("magic packet sent", "mac", mac, "iface", iface)
	return nil
}

func systemInterfaceAddrs(name string) ([]net.Addr, error) {
	ief, err := net.InterfaceByName(name)
	if err != nil {
		return nil, err
	}
	return ief.Addrs()
}

func selectIPv4Addr(iface string, addrs []net.Addr) (*net.UDPAddr, error) {
	for _, addr := range addrs {
		ipNet, ok := addr.(*net.IPNet)
		if !ok {
			continue
		}
		if !ipNet.IP.IsLoopback() && ipNet.IP.To4() != nil {
			return &net.UDPAddr{
				IP: ipNet.IP,
			}, nil
		}
	}
	return nil, fmt.Errorf("no IPv4 address associated with interface %s", iface)
}
