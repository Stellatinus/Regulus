package plugin

import "testing"

func TestValidateGrantPathRefusesWhatWouldGrantMore(t *testing.T) {
	for _, p := range []string{
		"/", "/var", "/var/lib", "/etc", "/run", "/var/run",
		"/var/lib/regulus-plugins/other", "/var/lib/regulus-plugin-admin/records",
		"/srv/a /var/lib/regulus", "/srv/a\nUser=root", "/srv/%h", "/srv/\"x",
	} {
		if err := ValidateGrantPath(p); err == nil {
			t.Errorf("ValidateGrantPath(%q) accepted it", p)
		}
	}
	for _, p := range []string{"/srv/media", "/var/spool/mail", "/etc/hosts"} {
		if err := ValidateGrantPath(p); err != nil {
			t.Errorf("ValidateGrantPath(%q): %v", p, err)
		}
	}
}
