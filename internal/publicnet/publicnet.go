// Package publicnet is the hub's one way to read an address that comes from
// outside it (an image registry, a screenshot of a store app): it connects only
// to public addresses, follows only a few https redirects and has a timeout, so
// that such an address cannot be used to reach the hub's own network. The
// address is checked when the connection is made, after the name is resolved.
//
// It does not decide which addresses are asked for, check what is received or
// bound its size: that is the caller's job. It ignores the proxy of the
// environment.
package publicnet

import (
	"errors"
	"net"
	"net/http"
	"syscall"
	"time"
)

// ErrBlockedAddress is the dial error for an address that is not public.
var ErrBlockedAddress = errors.New("address not allowed")

// Client returns a client that refuses loopback, private, link-local,
// multicast and unspecified addresses, gives up after timeout and follows at
// most maxHops redirects, only to https. A redirect it does not follow is
// returned as the response.
func Client(timeout time.Duration, maxHops int) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{DialContext: dialer(timeout).DialContext, TLSHandshakeTimeout: timeout, ResponseHeaderTimeout: timeout, MaxIdleConns: 2, DisableKeepAlives: true},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxHops || req.URL.Scheme != "https" {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func dialer(timeout time.Duration) *net.Dialer {
	return &net.Dialer{
		Timeout: timeout,
		Control: func(_, address string, _ syscall.RawConn) error {
			return check(address)
		},
	}
}

func check(address string) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrBlockedAddress
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return ErrBlockedAddress
	}
	return nil
}
