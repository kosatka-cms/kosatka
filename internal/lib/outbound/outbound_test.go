package outbound

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
	"time"
)

// TestForbidden - the server's own and the private networks' addresses
// (IPv4-mapped too, the metadata address, carrier-grade NAT, NAT64) are
// forbidden; public ones aren't.
func TestForbidden(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "127.8.8.8", "::1", "10.1.2.3", "172.16.0.1", "172.31.255.255", "192.168.1.1",
		"169.254.169.254", "0.0.0.0", "::", "100.64.0.1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "fd00::1", "fe80::1",
		"64:ff9b::a00:1", "224.0.0.1", "255.255.255.255", "198.18.0.1", "240.0.0.1"} {
		if !Forbidden(netip.MustParseAddr(a)) {
			t.Errorf("%s: not forbidden", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "1.1.1.1", "93.184.216.34", "172.32.0.1", "2606:4700:4700::1111", "::ffff:8.8.8.8"} {
		if Forbidden(netip.MustParseAddr(a)) {
			t.Errorf("%s: forbidden", a)
		}
	}
}

// TestCheckURL - only an http(s) address with a host; localhost and the
// server's own or private IP addresses refused unless allowed; a host
// name passes (checked when connecting).
func TestCheckURL(t *testing.T) {
	t.Cleanup(func() { SetAllowPrivate(false) })
	for raw, want := range map[string]error{
		"https://hooks.example.com/x": nil,
		"http://8.8.8.8:8080/hook":    nil,
		"ftp://example.com/":          ErrURLScheme,
		"example.com/hook":            ErrURLScheme,
		"https://":                    ErrURLHost,
		"http://localhost:5678/hook":  ErrForbiddenAddress,
		"http://api.localhost/":       ErrForbiddenAddress,
		"http://127.0.0.1/":           ErrForbiddenAddress,
		"http://[::1]:80/":            ErrForbiddenAddress,
		"http://169.254.169.254/":     ErrForbiddenAddress,
		"http://10.0.0.5/":            ErrForbiddenAddress,
	} {
		if err := CheckURL(raw); !errors.Is(err, want) && (err != nil || want != nil) {
			t.Errorf("%s: %v, want %v", raw, err, want)
		}
	}
	SetAllowPrivate(true)
	if err := CheckURL("http://localhost:5678/hook"); err != nil {
		t.Errorf("allowed, localhost: %v", err)
	}
}

// TestClient - a request to the server itself is refused when connecting
// unless allowed; allowed, it goes, a redirect not followed.
func TestClient(t *testing.T) {
	t.Cleanup(func() { SetAllowPrivate(false) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/moved" {
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	t.Cleanup(srv.Close)
	c := Client(5 * time.Second)

	if resp, err := c.Get(srv.URL); !errors.Is(err, ErrForbiddenAddress) {
		if resp != nil {
			_ = resp.Body.Close()
		}
		t.Fatalf("to 127.0.0.1: %v, want refused", err)
	}
	SetAllowPrivate(true)
	resp, err := c.Get(srv.URL)
	if err != nil || resp.StatusCode != http.StatusNoContent {
		t.Fatalf("allowed: %v %v", resp, err)
	}
	_ = resp.Body.Close()
	resp, err = c.Get(srv.URL + "/moved")
	if err != nil || resp.StatusCode != http.StatusFound {
		t.Fatalf("a redirect: %v %v, want the 302 itself", resp, err)
	}
	_ = resp.Body.Close()
}
