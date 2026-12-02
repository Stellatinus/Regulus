package update

import "os"

// The small JSON files that an unprivileged process and a root helper pass to
// each other (request.json and result.json of the update helper) are read and
// written with the same care wherever they are used: the helper of the system
// packages (internal/apt) shares these three functions instead of having its
// own, so a fix to one is a fix to both.

// WriteControl writes v as JSON to path, all at once (a temporary file renamed
// into place), with the given mode.
func WriteControl(path string, v any, mode os.FileMode) error { return writeJSON(path, v, mode) }

// ReadControl reads the JSON file at path into v. A file that is not a regular
// file (a link, a FIFO, a directory), is larger than 64 KiB, or does not parse
// is not one: ok is false and nothing is followed or waited for.
func ReadControl(path string, v any) (ok bool) { return readJSON(path, v) }

// TakeControl reads the request at path into v and removes whatever is at that
// place, valid or not, so that the file that woke a helper (a systemd path unit
// starts it for as long as the file exists) cannot wake it again. present is
// false when there was nothing; valid is false when something was there that is
// not a request.
func TakeControl(path string, v any) (present, valid bool) {
	if _, err := os.Lstat(path); err != nil {
		return false, false
	}
	ok := readJSON(path, v)
	_ = os.Remove(path)
	return true, ok
}
