// Package outbound - the HTTP requests the site makes to addresses its
// administrators give (a webhook's URL): they don't reach the server
// itself or the private networks - what only the server sees, the
// cloud's metadata address among them - unless the config allows it
// (outbound.allow_private_networks: a receiver next to the site, a local
// site's tests). The address is checked when the connection is made,
// after the name is resolved, so a name resolving to such an address
// later doesn't get through either.
package outbound

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// ErrForbiddenAddress - the address is the server's own or a private
// network's, and the config doesn't allow them.
var ErrForbiddenAddress = errors.New("the address is the server's own or a private network's")

// allowPrivate - the config's outbound.allow_private_networks
// (SetAllowPrivate).
var allowPrivate atomic.Bool

// SetAllowPrivate sets whether the requests may go to the server itself
// and the private networks (the config, at startup; tests).
func SetAllowPrivate(on bool) { allowPrivate.Store(on) }

// AllowPrivate - whether they may (SetAllowPrivate).
func AllowPrivate() bool { return allowPrivate.Load() }

// special - the networks no request goes to unless allowed, besides
// those netip.Addr names: loopback, private (10/8, 172.16/12,
// 192.168/16, fc00::/7), link-local (169.254/16 - the cloud's metadata
// address - and fe80::/10), unspecified, multicast.
var special = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),       // "this network"
	netip.MustParsePrefix("100.64.0.0/10"),   // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),    // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),   // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),     // reserved, broadcast
	netip.MustParsePrefix("64:ff9b::/96"),    // NAT64: an IPv4 address inside
	netip.MustParsePrefix("64:ff9b:1::/48"),  // local NAT64
	netip.MustParsePrefix("2002::/16"),       // 6to4: an IPv4 address inside
	netip.MustParsePrefix("2001::/32"),       // Teredo
	netip.MustParsePrefix("100::/64"),        // discard
	netip.MustParsePrefix("2001:db8::/32"),   // documentation
	netip.MustParsePrefix("fec0::/10"),       // site-local (deprecated)
	netip.MustParsePrefix("::ffff:0:0:0/96"), // IPv4-translated
	netip.MustParsePrefix("192.88.99.0/24"),  // 6to4 relay anycast
	netip.MustParsePrefix("255.255.255.255/32"),
}

// Forbidden - whether ip is one no request goes to unless allowed.
func Forbidden(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range special {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// control - the dialer's check of the address a connection is about to
// be made to (resolved already).
func control(_, address string, _ syscall.RawConn) error {
	if AllowPrivate() {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrForbiddenAddress, address)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || Forbidden(ip) {
		return fmt.Errorf("%w: %s", ErrForbiddenAddress, host)
	}
	return nil
}

// transport - the clients' (Client): connections checked by control, no
// proxy from the environment (it would be the one connected to).
var transport = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: control}).DialContext,
	ForceAttemptHTTP2:     true,
	MaxIdleConns:          20,
	MaxIdleConnsPerHost:   2,
	IdleConnTimeout:       90 * time.Second,
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: time.Second,
	ResponseHeaderTimeout: 30 * time.Second,
}

// Client - an HTTP client for such requests: the addresses checked, a
// redirect not followed (the response is the redirect's), timeout for
// the whole request.
func Client(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:       timeout,
		Transport:     transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// maxRedirects - how many redirects a download (Downloads) follows.
const maxRedirects = 5

// Downloads - a client for the files a person's table or an old site names:
// as Client, but a redirect is followed (http:// to https://, to "www", to
// where a file is kept now), up to maxRedirects of them. The address each
// one leads to is checked as the first is.
func Downloads(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > maxRedirects {
				return errors.New("too many redirects")
			}
			return nil
		},
	}
}

// Errors of CheckURL.
var (
	// ErrURLScheme - not an http:// or https:// address.
	ErrURLScheme = errors.New("the address isn't http:// or https://")
	// ErrURLHost - no host in the address.
	ErrURLHost = errors.New("the address has no host")
)

// CheckURL - why raw can't be such a request's address: not http(s), no
// host, or - unless allowed - the server's own (localhost, an IP address
// of the server or a private network). A host name is checked when
// connecting (Client).
func CheckURL(raw string) error {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ErrURLHost
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ErrURLScheme
	}
	host := u.Hostname()
	if host == "" {
		return ErrURLHost
	}
	if AllowPrivate() {
		return nil
	}
	if h := strings.ToLower(strings.TrimSuffix(host, ".")); h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return fmt.Errorf("%w: %s", ErrForbiddenAddress, host)
	}
	if ip, err := netip.ParseAddr(host); err == nil && Forbidden(ip) {
		return fmt.Errorf("%w: %s", ErrForbiddenAddress, host)
	}
	return nil
}
