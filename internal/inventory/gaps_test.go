package inventory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"testing"
)

func TestLastlog2AndWtmpdb(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, root, "/etc/passwd", "alice:x:1000:1000::/home/alice:/bin/bash\nbob:x:1001:1001::/home/bob:/bin/bash\n")
	mustWrite(t, root, "/etc/group", "alice:x:1000:\nbob:x:1001:\n")

	// Create lastlog2.db with alice's last login.
	ll2Path := filepath.Join(root, "var/lib/lastlog/lastlog2.db")
	if err := os.MkdirAll(filepath.Dir(ll2Path), 0o755); err != nil {
		t.Fatal(err)
	}
	db1, err := sql.Open("sqlite", ll2Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db1.Exec(`CREATE TABLE Lastlog2 (Name TEXT PRIMARY KEY, Time INTEGER, TTY TEXT, RemoteHost TEXT, Service TEXT);
		INSERT INTO Lastlog2 (Name, Time, TTY, RemoteHost, Service) VALUES ('alice', 1734000000, 'pts/0', '10.0.0.5', 'sshd');`); err != nil {
		t.Fatal(err)
	}
	_ = db1.Close()

	// Create wtmp.db with bob's last login (microseconds).
	wtmpPath := filepath.Join(root, "var/lib/wtmpdb/wtmp.db")
	if err := os.MkdirAll(filepath.Dir(wtmpPath), 0o755); err != nil {
		t.Fatal(err)
	}
	db2, err := sql.Open("sqlite", wtmpPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db2.Exec(`CREATE TABLE wtmp (ID INTEGER, Type INTEGER, User TEXT, Start INTEGER, End INTEGER, Host TEXT);
		INSERT INTO wtmp (ID, Type, User, Start, End, Host) VALUES (1, 7, 'bob', 1734100000000000, 0, '10.0.0.9');`); err != nil {
		t.Fatal(err)
	}
	_ = db2.Close()

	c := New()
	c.Root = root
	snap := c.Collect(context.Background(), TriggerRequest)
	users := snap.GetUsers().GetUsers()
	if len(users) != 2 {
		t.Fatalf("users = %d, want 2", len(users))
	}
	byName := map[string]*struct {
		sec  int64
		from string
	}{}
	for _, u := range users {
		var sec int64
		if u.LastLogin != nil {
			sec = u.LastLogin.Seconds
		}
		byName[u.Name] = &struct {
			sec  int64
			from string
		}{sec: sec, from: u.LastLoginFrom}
	}
	if byName["alice"].sec != 1734000000 || byName["alice"].from != "10.0.0.5" {
		t.Fatalf("alice = %+v, want 1734000000 / 10.0.0.5", byName["alice"])
	}
	if byName["bob"].sec != 1734100000 || byName["bob"].from != "10.0.0.9" {
		t.Fatalf("bob = %+v, want 1734100000 / 10.0.0.9", byName["bob"])
	}
}

func TestPCIAndUSBIDNames(t *testing.T) {
	root := t.TempDir()
	mustWrite(t, root, "/usr/share/misc/pci.ids", "8086  Intel Corporation\n\t15bc  Ethernet Connection (7) I219-V\n")
	mustWrite(t, root, "/usr/share/misc/usb.ids", "1d6b  Linux Foundation\n\t0002  2.0 root hub\n")

	mustWrite(t, root, "/sys/bus/pci/devices/0000:00:1f.6/vendor", "0x8086\n")
	mustWrite(t, root, "/sys/bus/pci/devices/0000:00:1f.6/device", "0x15bc\n")
	mustWrite(t, root, "/sys/bus/pci/devices/0000:00:1f.6/class", "0x020000\n")

	mustWrite(t, root, "/sys/bus/usb/devices/1-1/idVendor", "1d6b\n")
	mustWrite(t, root, "/sys/bus/usb/devices/1-1/idProduct", "0002\n")
	mustWrite(t, root, "/sys/bus/usb/devices/1-1/bDeviceClass", "09\n")

	c := New()
	c.Root = root
	snap := c.Collect(context.Background(), TriggerRequest)
	hw := snap.GetHardware()
	if len(hw.Pci) != 1 || hw.Pci[0].Vendor != "Intel Corporation" || hw.Pci[0].Product != "Ethernet Connection (7) I219-V" {
		t.Fatalf("pci = %+v", hw.Pci)
	}
	if len(hw.Usb) != 1 || hw.Usb[0].Vendor != "Linux Foundation" || hw.Usb[0].Product != "2.0 root hub" {
		t.Fatalf("usb = %+v", hw.Usb)
	}
}

func mustWrite(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
