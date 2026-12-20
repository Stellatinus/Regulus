package inventory

import (
	"bufio"
	"os"
	"strings"
)

type hwIDDB struct {
	vendors  map[string]string
	products map[string]string // "vvvv:dddd" -> name
}

func (c *Collector) loadIDs(paths ...string) hwIDDB {
	db := hwIDDB{
		vendors:  map[string]string{},
		products: map[string]string{},
	}
	for _, p := range paths {
		f, err := c.open(p)
		if err != nil {
			continue
		}
		func() {
			defer func() { _ = f.Close() }()
			sc := bufio.NewScanner(f)
			// Some lines can be long, keep a reasonable buffer.
			sc.Buffer(make([]byte, 0, 8192), 64*1024)
			var curVendor string
			for sc.Scan() {
				line := sc.Text()
				if line == "" || strings.HasPrefix(line, "#") {
					continue
				}
				// Stop at PCI device class section ("C 00 ...") or USB class section.
				if strings.HasPrefix(line, "C ") {
					break
				}
				if strings.HasPrefix(line, "\t\t") {
					// Subsystem line; ignore.
					continue
				}
				if strings.HasPrefix(line, "\t") {
					if curVendor == "" {
						continue
					}
					rest := line[1:]
					if len(rest) < 6 || rest[4] != ' ' {
						continue
					}
					id := strings.ToLower(rest[:4])
					name := strings.TrimSpace(rest[4:])
					if name != "" {
						db.products[curVendor+":"+id] = cut(name)
					}
					continue
				}
				if len(line) >= 6 && line[4] == ' ' {
					id := strings.ToLower(line[:4])
					if isHex4(id) {
						curVendor = id
						name := strings.TrimSpace(line[4:])
						if name != "" {
							db.vendors[id] = cut(name)
						}
						continue
					}
				}
				curVendor = ""
			}
		}()
		if len(db.vendors) > 0 {
			return db
		}
	}
	return db
}

func (db hwIDDB) lookup(vendorID, deviceID string) (vendor, product string) {
	v := strings.ToLower(strings.TrimSpace(vendorID))
	d := strings.ToLower(strings.TrimSpace(deviceID))
	if v == "" {
		return "", ""
	}
	vendor = db.vendors[v]
	if d != "" {
		product = db.products[v+":"+d]
	}
	return vendor, product
}

func isHex4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := 0; i < 4; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

func (c *Collector) resolvePath(p string) string {
	if c.Root == "" || c.Root == "/" {
		return p
	}
	return c.Root + string(os.PathSeparator) + strings.TrimPrefix(p, "/")
}

func (c *Collector) udevNames(unit string) (vendor, product string) {
	content, err := c.readFile("/run/udev/data/" + unit)
	if err != nil {
		return "", ""
	}
	for _, line := range strings.Split(content, "\n") {
		if v, ok := strings.CutPrefix(line, "E:ID_VENDOR_FROM_DATABASE="); ok {
			vendor = cut(strings.TrimSpace(v))
		} else if p, ok := strings.CutPrefix(line, "E:ID_MODEL_FROM_DATABASE="); ok {
			product = cut(strings.TrimSpace(p))
		}
	}
	return vendor, product
}
