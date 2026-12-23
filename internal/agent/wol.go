package agent

import (
	"fmt"
	"net"
	"strings"
)

// buildMagicPacket builds the 102-byte Wake-on-LAN magic packet for a 6-byte
// Ethernet MAC address (#706).
func buildMagicPacket(macStr string) ([]byte, error) {
	hw, err := net.ParseMAC(strings.TrimSpace(macStr))
	if err != nil {
		return nil, fmt.Errorf("invalid MAC address %q: %w", macStr, err)
	}
	if len(hw) != 6 {
		return nil, fmt.Errorf("MAC address %q must be 6 bytes", macStr)
	}
	pkt := make([]byte, 6+16*6)
	for i := range 6 {
		pkt[i] = 0xff
	}
	for i := range 16 {
		copy(pkt[6+i*6:], hw)
	}
	return pkt, nil
}

// sendWakeOnLan broadcasts a Wake-on-LAN magic packet on UDP port 9 (#706).
func sendWakeOnLan(macStr, broadcast string) error {
	pkt, err := buildMagicPacket(macStr)
	if err != nil {
		return err
	}
	addr := strings.TrimSpace(broadcast)
	if addr == "" {
		addr = "255.255.255.255"
	}
	if !strings.Contains(addr, ":") {
		addr = net.JoinHostPort(addr, "9")
	}
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.Write(pkt)
	return err
}
