package main

import (
	"slices"
	"testing"
)

func TestNodeAccessSwitchCommand(t *testing.T) {
	for _, tc := range []struct {
		euid int
		on   bool
		name string
		args []string
	}{
		{0, true, "/usr/bin/regulus", []string{"node-access", "enable"}},
		{0, false, "/usr/bin/regulus", []string{"node-access", "disable"}},
		{1000, true, "sudo", []string{"-n", "/usr/bin/regulus", "node-access", "enable"}},
		{1000, false, "sudo", []string{"-n", "/usr/bin/regulus", "node-access", "disable"}},
	} {
		name, args := nodeAccessSwitchCommand(tc.euid, "/usr/bin/regulus", tc.on)
		if name != tc.name || !slices.Equal(args, tc.args) {
			t.Errorf("euid %d on %v: %s %v, want %s %v", tc.euid, tc.on, name, args, tc.name, tc.args)
		}
	}
}

func TestSudoRefused(t *testing.T) {
	if !sudoRefused("sudo: a password is required\n") || !sudoRefused("sudo: a terminal is required to read the password") {
		t.Error("a sudo refusal was not recognised")
	}
	if sudoRefused("regulus: sshd is installed but not running") {
		t.Error("an error of the command itself is not a sudo refusal")
	}
}
