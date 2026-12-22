package inventory

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"

	_ "modernc.org/sqlite" // read-only driver for lastlog2 and wtmpdb
)

type loginRecord struct {
	at   time.Time
	from string
}

// readLastlog2 reads /var/lib/lastlog/lastlog2.db (util-linux 2.40+, Debian 13,
// Ubuntu 25.04+) keyed by user name. Returns (nil, nil) if the file does not exist.
func (c *Collector) readLastlog2() (map[string]loginRecord, error) {
	p := c.resolvePath("/var/lib/lastlog/lastlog2.db")
	if _, err := os.Stat(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+p+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	rows, err := db.Query(`SELECT Name, Time, COALESCE(RemoteHost, '') FROM Lastlog2 WHERE Time > 0`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := map[string]loginRecord{}
	for rows.Next() {
		var name, host string
		var ts int64
		if err := rows.Scan(&name, &ts, &host); err != nil {
			continue
		}
		if name == "" || ts <= 0 {
			continue
		}
		out[name] = loginRecord{at: time.Unix(ts, 0).UTC(), from: cut(strings.TrimSpace(host))}
	}
	return out, rows.Err()
}

// readWtmpdb reads /var/lib/wtmpdb/wtmp.db keyed by user name (most recent
// user process login, Type = 7). Returns (nil, nil) if the file does not exist.
func (c *Collector) readWtmpdb() (map[string]loginRecord, error) {
	p := c.resolvePath("/var/lib/wtmpdb/wtmp.db")
	if _, err := os.Stat(p); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	db, err := sql.Open("sqlite", "file:"+p+"?mode=ro")
	if err != nil {
		return nil, err
	}
	defer func() { _ = db.Close() }()

	rows, err := db.Query(`SELECT User, Start, COALESCE(Host, '') FROM wtmp WHERE Type = 7 AND Start > 0 ORDER BY Start DESC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := map[string]loginRecord{}
	for rows.Next() {
		var user, host string
		var start int64
		if err := rows.Scan(&user, &start, &host); err != nil {
			continue
		}
		if user == "" || start <= 0 {
			continue
		}
		if _, exists := out[user]; exists {
			continue
		}
		// wtmpdb stores Start in microseconds since epoch; accept seconds too.
		at := time.Unix(start, 0).UTC()
		if start > 1_000_000_000_000 {
			at = time.UnixMicro(start).UTC()
		}
		out[user] = loginRecord{at: at, from: cut(strings.TrimSpace(host))}
	}
	return out, rows.Err()
}
