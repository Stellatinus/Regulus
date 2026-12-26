package publicnet

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestCheckAndClientRefuseNonPublicAddresses(t *testing.T) {
	for _, a := range []string{"127.0.0.1:443", "[::1]:443", "10.0.0.1:443", "192.168.1.1:443", "172.16.0.1:443", "169.254.169.254:80", "[fe80::1]:443", "[fd00::1]:443", "[::ffff:127.0.0.1]:443", "0.0.0.0:80", "224.0.0.1:80", "nonsense"} {
		if !errors.Is(check(a), ErrBlockedAddress) {
			t.Errorf("check(%q) allowed", a)
		}
	}
	if err := check("93.184.216.34:443"); err != nil {
		t.Errorf("public address refused: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("the loopback server was reached")
	}))
	defer srv.Close()
	resp, err := Client(time.Second, 3).Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
	}
	if !errors.Is(err, ErrBlockedAddress) {
		t.Errorf("Get(loopback) = %v, want ErrBlockedAddress", err)
	}
}

func TestRedirectsOnlyToHTTPS(t *testing.T) {
	c := Client(time.Second, 1)
	req := func(u string) *http.Request { r, _ := http.NewRequest(http.MethodGet, u, nil); return r }
	if err := c.CheckRedirect(req("https://a.example/"), []*http.Request{req("https://b.example/")}); err != nil {
		t.Errorf("https redirect refused: %v", err)
	}
	if c.CheckRedirect(req("http://a.example/"), []*http.Request{req("https://b.example/")}) == nil {
		t.Error("redirect to http followed")
	}
	if c.CheckRedirect(req("https://a.example/"), make([]*http.Request, 2)) == nil {
		t.Error("too many redirects followed")
	}
}
