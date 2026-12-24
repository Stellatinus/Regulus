package agent

import (
	"bytes"
	"net"
	"testing"

	agentv1 "github.com/CodexCircle/Regulus/internal/gen/regulus/agent/v1"
)

func TestBuildMagicPacket(t *testing.T) {
	pkt, err := buildMagicPacket("aa:bb:cc:dd:ee:ff")
	if err != nil {
		t.Fatalf("buildMagicPacket: %v", err)
	}
	if len(pkt) != 102 {
		t.Fatalf("len = %d, want 102", len(pkt))
	}
	if !bytes.Equal(pkt[:6], []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}) {
		t.Fatalf("missing sync stream: %x", pkt[:6])
	}
	mac := []byte{0xaa, 0xbb, 0xcc, 0xdd, 0xee, 0xff}
	for i := range 16 {
		if !bytes.Equal(pkt[6+i*6:6+(i+1)*6], mac) {
			t.Fatalf("repetition %d mismatch", i)
		}
	}
	for _, bad := range []string{"not-a-mac", "00:00:00:00:fe:80:00:00"} {
		if _, err := buildMagicPacket(bad); err == nil {
			t.Fatalf("%q: expected an error", bad)
		}
	}
}

func TestSendMagicPacketLoopback(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()

	if err := sendMagicPacket("00:11:22:33:44:55", pc.LocalAddr().String()); err != nil {
		t.Fatalf("sendMagicPacket: %v", err)
	}
	buf := make([]byte, 256)
	n, _, err := pc.ReadFrom(buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != 102 {
		t.Fatalf("received %d bytes, want 102", n)
	}
}

// The packet goes only to the broadcast address of a network the agent is on:
// the hub cannot point it anywhere else.
func TestWakeAddress(t *testing.T) {
	routes := []*agentv1.InventoryRoute{
		{Destination: "default", Gateway: "192.0.2.1", Family: "inet", Interface: "eth0"},
		{Destination: "192.0.2.0/24", Family: "inet", Interface: "eth0"},
		{Destination: "10.1.0.0/20", Family: "inet", Interface: "eth1"},
		{Destination: "198.51.100.0/24", Gateway: "192.0.2.1", Family: "inet", Interface: "eth0"},
	}
	for subnet, want := range map[string]string{
		"192.0.2.0/24": "192.0.2.255:9",
		"10.1.0.0/20":  "10.1.15.255:9",
	} {
		got, err := wakeAddress(subnet, routes)
		if err != nil || got != want {
			t.Errorf("wakeAddress(%s) = %q, %v; want %s", subnet, got, err, want)
		}
	}
	for _, subnet := range []string{"", "203.0.113.0/24", "198.51.100.0/24", "192.0.2.7/32", "0.0.0.0/0", "192.0.2.9:53"} {
		if got, err := wakeAddress(subnet, routes); err == nil {
			t.Errorf("wakeAddress(%q) = %q, want refused", subnet, got)
		}
	}
}
