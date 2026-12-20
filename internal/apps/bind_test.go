package apps

import (
	"strings"
	"testing"
)

func TestValidateBindAddress(t *testing.T) {
	for _, valid := range []string{"127.0.0.1", "0.0.0.0", "192.168.1.10", "::1", "::"} {
		got, err := ValidateBindAddress(valid)
		if err != nil {
			t.Errorf("ValidateBindAddress(%q) = %v", valid, err)
		}
		if got == "" {
			t.Errorf("ValidateBindAddress(%q) returned empty string", valid)
		}
	}
	for _, invalid := range []string{"", "   ", "localhost", "127.0.0.1:8080", "999.0.0.1", "example.com"} {
		if _, err := ValidateBindAddress(invalid); err == nil {
			t.Errorf("ValidateBindAddress(%q) = nil, want error", invalid)
		}
	}
}

func TestApplyDefaultBindAddress(t *testing.T) {
	in := `services:
  web:
    image: nginx@sha256:0000000000000000000000000000000000000000000000000000000000000000
    ports:
      - "8080:80"
      - "0.0.0.0:8443:443/tcp"
      - target: 3000
        published: 3000
      - target: 9000
        published: 9000
        host_ip: 10.0.0.5
`
	out, err := ApplyDefaultBindAddress(in, "127.0.0.1")
	if err != nil {
		t.Fatalf("ApplyDefaultBindAddress: %v", err)
	}
	if !strings.Contains(out, "127.0.0.1:8080:80") {
		t.Fatalf("expected default bind on 8080:80, got:\n%s", out)
	}
	if !strings.Contains(out, "0.0.0.0:8443:443/tcp") {
		t.Fatalf("expected explicit 0.0.0.0 bind preserved, got:\n%s", out)
	}
	if !strings.Contains(out, "\"host_ip\": \"127.0.0.1\"") && !strings.Contains(out, "host_ip: 127.0.0.1") {
		t.Fatalf("expected host_ip 127.0.0.1 on mapping port, got:\n%s", out)
	}
	if !strings.Contains(out, "host_ip: 10.0.0.5") {
		t.Fatalf("expected explicit host_ip: 10.0.0.5 preserved, got:\n%s", out)
	}
}
