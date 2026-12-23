package agent

import (
	"bytes"
	"net"
	"testing"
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
	if _, err := buildMagicPacket("not-a-mac"); err == nil {
		t.Fatal("expected error for invalid MAC")
	}
}

func TestSendWakeOnLanLoopback(t *testing.T) {
	pc, err := net.ListenPacket("udp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = pc.Close() }()

	if err := sendWakeOnLan("00:11:22:33:44:55", pc.LocalAddr().String()); err != nil {
		t.Fatalf("sendWakeOnLan: %v", err)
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
