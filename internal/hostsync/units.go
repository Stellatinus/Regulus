package hostsync

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

const (
	// UnitMarkerPrefix identifies systemd units written by regulus host-sync (#1356).
	UnitMarkerPrefix = "# Managed by regulus host-sync"
	// UnitMarkerLine is the full ownership header line written by host-sync.
	UnitMarkerLine = "# Managed by regulus host-sync; do not edit — override via drop-in or remove this line to keep local edits"
	// UnitHashPrefix precedes the SHA-256 hex digest of the unit body.
	UnitHashPrefix = "# regulus-hostsync-sha256: "
)

// MarkUnit prepends the host-sync ownership marker and body SHA-256 hash (#1356).
func MarkUnit(body []byte) []byte {
	sum := sha256.Sum256(body)
	var buf bytes.Buffer
	buf.WriteString(UnitMarkerLine)
	buf.WriteByte('\n')
	buf.WriteString(UnitHashPrefix)
	buf.WriteString(hex.EncodeToString(sum[:]))
	buf.WriteByte('\n')
	buf.Write(body)
	return buf.Bytes()
}

// ParseManagedUnit checks whether data carries an unmodified host-sync marker
// and matching body SHA-256 hash. It returns the unit body and true when
// unmodified, or (nil, false) if the marker is missing or the body was edited.
func ParseManagedUnit(data []byte) ([]byte, bool) {
	nl1 := bytes.IndexByte(data, '\n')
	if nl1 < 0 {
		return nil, false
	}
	line1 := strings.TrimSuffix(string(data[:nl1]), "\r")
	if !strings.HasPrefix(line1, UnitMarkerPrefix) {
		return nil, false
	}
	rest1 := data[nl1+1:]
	nl2 := bytes.IndexByte(rest1, '\n')
	if nl2 < 0 {
		return nil, false
	}
	line2 := strings.TrimSuffix(string(rest1[:nl2]), "\r")
	if !strings.HasPrefix(line2, UnitHashPrefix) {
		return nil, false
	}
	wantHex := strings.TrimSpace(strings.TrimPrefix(line2, UnitHashPrefix))
	if len(wantHex) != sha256.Size*2 {
		return nil, false
	}
	body := rest1[nl2+1:]
	sum := sha256.Sum256(body)
	if !strings.EqualFold(wantHex, hex.EncodeToString(sum[:])) {
		return nil, false
	}
	return body, true
}

// writeManagedUnit writes want (with marker+hash) to o.WriteDir/<name> if it is
// missing or still carries an unmodified host-sync marker+hash. If an
// administrator created or edited the file, it refuses to overwrite (UPD-6).
func writeManagedUnit(o Options, name string, want []byte) (written, refused bool, err error) {
	dst := filepath.Join(o.WriteDir, name)
	existing, rerr := os.ReadFile(dst)
	if rerr == nil {
		body, ok := ParseManagedUnit(existing)
		if !ok {
			return false, true, nil
		}
		if bytes.Equal(body, want) {
			return false, false, nil
		}
	} else if !errors.Is(rerr, fs.ErrNotExist) {
		return false, false, rerr
	}
	if werr := writeFile(dst, MarkUnit(want), 0o644); werr != nil {
		return false, false, werr
	}
	return true, false, nil
}

// canSyncChangedUnit reports whether Sync/Repair can overwrite an existing
// differing unit in o.WriteDir without overriding an administrator's file.
func canSyncChangedUnit(o Options, name string) bool {
	if o.Units == nil || o.WriteDir == "" {
		return false
	}
	dst := filepath.Join(o.WriteDir, name)
	existing, err := os.ReadFile(dst)
	if err == nil {
		_, ok := ParseManagedUnit(existing)
		return ok
	}
	return errors.Is(err, fs.ErrNotExist)
}
