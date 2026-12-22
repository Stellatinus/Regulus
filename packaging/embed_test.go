package packaging

import (
	"os"
	"strings"
	"testing"
)

// Every unit file of the package is embedded: a unit added to packaging/ that
// is not in the embedded set would never be compared with the installed one
// (#254).
func TestEveryUnitFileIsEmbedded(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".service") && !strings.HasSuffix(e.Name(), ".path") && !strings.HasSuffix(e.Name(), ".socket") {
			continue
		}
		n++
		got, err := Units.ReadFile(e.Name())
		disk, derr := os.ReadFile(e.Name())
		if err != nil || derr != nil || string(got) != string(disk) {
			t.Errorf("%s is not embedded as it is on disk", e.Name())
		}
	}
	if n < 10 {
		t.Errorf("only %d unit files found in packaging/", n)
	}
}

// The embedded units are the files of the package, not copies: this fails if
// one is not embedded or does not say what the helper needs.
func TestEmbeddedUnitsAreThePackagesFiles(t *testing.T) {
	for name, want := range map[string]string{
		"regulus-plugin-apply.path":    "PathExists=/var/lib/regulus/plugin-apply/request.json",
		"regulus-plugin-apply.service": "ExecStart=/usr/bin/regulus plugin-apply",
		"regulus-apt.path":             "PathExists=/var/lib/regulus/apt-apply/request.json",
		"regulus-apt.service":          "ExecStart=/usr/bin/regulus apt-apply --data-dir /var/lib/regulus ",
		"regulus-agent-apt.path":       "PathExists=/var/lib/regulus-agent/apt-apply/request.json",
		"regulus-agent-apt.service":    "ExecStart=/usr/bin/regulus apt-apply --data-dir /var/lib/regulus-agent ",
		"regulus-power.path":           "PathExists=/var/lib/regulus/power-apply/request.json",
		"regulus-power.service":        "ExecStart=/usr/bin/regulus power-apply --data-dir /var/lib/regulus\n",
		"regulus-agent-power.path":     "PathExists=/var/lib/regulus-agent/power-apply/request.json",
		"regulus-agent-power.service":  "ExecStart=/usr/bin/regulus power-apply --data-dir /var/lib/regulus-agent\n",
		"regulus-apps.path":            "PathExists=/var/lib/regulus/apps-apply/request.json",
		"regulus-apps.service":         "ExecStart=/usr/bin/regulus apps-apply --data-dir /var/lib/regulus ",
		"regulus-agent-apps.path":      "PathExists=/var/lib/regulus-agent/apps-apply/request.json",
		"regulus-agent-apps.service":   "ExecStart=/usr/bin/regulus apps-apply --data-dir /var/lib/regulus-agent ",
		"regulus-smart.path":           "PathExists=/var/lib/regulus/smart-read/request.json",
		"regulus-smart.service":        "ExecStart=/usr/bin/regulus smart-read --data-dir /var/lib/regulus\n",
		"regulus-agent-smart.path":     "PathExists=/var/lib/regulus-agent/smart-read/request.json",
		"regulus-agent-smart.service":  "ExecStart=/usr/bin/regulus smart-read --data-dir /var/lib/regulus-agent\n",
		"regulus-helper.socket":        "ListenStream=/run/regulus/helper.sock",
		"regulus-helper.service":       "ExecStart=/usr/bin/regulus root-helper",
		"regulus-plugin@.service":      "StateDirectory=regulus-plugins/%i",
	} {
		got, err := Units.ReadFile(name)
		if err != nil {
			t.Fatalf("%s is not embedded: %v", name, err)
		}
		if !strings.Contains(string(got), want) {
			t.Errorf("%s does not contain %q", name, want)
		}
		disk, err := os.ReadFile(name)
		if err != nil || string(disk) != string(got) {
			t.Errorf("%s: the embedded copy differs from the file", name)
		}
	}
}
