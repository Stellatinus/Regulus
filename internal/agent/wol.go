package agent

import (
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"strings"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
	"github.com/CodexCircle/Regulus/internal/inventory"
)

// wakePort is the UDP port magic packets are sent to (discard).
const wakePort = 9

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

// wakeAddress is where the packet for a network goes: the directed broadcast
// address of subnet, which has to be a network this machine is on itself
// (routes). The hub names the network and never the address, so it cannot make
// an agent send a datagram anywhere else.
func wakeAddress(subnet string, routes []*agentv1.InventoryRoute) (string, error) {
	want, err := netip.ParsePrefix(subnet)
	if err != nil {
		return "", fmt.Errorf("invalid network %q", subnet)
	}
	for _, r := range routes {
		p, ok := inventory.ConnectedSubnet(r)
		if !ok || p != want {
			continue
		}
		a := p.Addr().As4()
		v := binary.BigEndian.Uint32(a[:]) | ^uint32(0)>>p.Bits()
		binary.BigEndian.PutUint32(a[:], v)
		return netip.AddrPortFrom(netip.AddrFrom4(a), wakePort).String(), nil
	}
	return "", fmt.Errorf("this server is not on the network %s", want)
}

// sendMagicPacket sends one magic packet for macStr to addr over UDP. Go sets
// SO_BROADCAST on its datagram sockets.
func sendMagicPacket(macStr, addr string) error {
	pkt, err := buildMagicPacket(macStr)
	if err != nil {
		return err
	}
	conn, err := net.Dial("udp4", addr)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	_, err = conn.Write(pkt)
	return err
}

// wakeOnLan answers Command.wake_on_lan (#706).
func wakeOnLan(cmd *agentv1.WakeOnLan) error {
	addr, err := wakeAddress(cmd.GetSubnet(), inventory.New().Routes())
	if err != nil {
		return err
	}
	return sendMagicPacket(cmd.GetMacAddress(), addr)
}
