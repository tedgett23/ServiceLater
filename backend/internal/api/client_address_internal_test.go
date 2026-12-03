package api

import (
	"net/http/httptest"
	"net/netip"
	"testing"
)

// Security review M5: X-Forwarded-For is believed only from a trusted proxy, and then read from the right, so a
// client cannot name itself as someone else; with no proxy trusted it is ignored.
func TestTheClientAddressTrustsOnlyNamedProxies(t *testing.T) {
	proxies := []netip.Prefix{netip.MustParsePrefix("172.16.0.0/12"), netip.MustParsePrefix("10.1.2.3/32")}
	for _, c := range []struct{ remote, xff, want string }{
		{"203.0.113.9:5000", "", "203.0.113.9"},
		{"203.0.113.9:5000", "198.51.100.1", "203.0.113.9"},           // not from a proxy: the header is ignored
		{"172.18.0.5:5000", "198.51.100.1", "198.51.100.1"},           // the web container passing the client on
		{"172.18.0.5:5000", "1.2.3.4, 198.51.100.1", "198.51.100.1"},  // what the client wrote first is not believed
		{"172.18.0.5:5000", "198.51.100.1, 10.1.2.3", "198.51.100.1"}, // through two proxies
		{"172.18.0.5:5000", "", "172.18.0.5"},                         // a proxy that said nothing
		{"172.18.0.5:5000", "garbage, 198.51.100.1", "198.51.100.1"},  // stops at the client, never reads further
		{"[::ffff:172.18.0.5]:5000", "198.51.100.1", "198.51.100.1"},  // IPv4 in IPv6
	} {
		r := httptest.NewRequestWithContext(t.Context(), "POST", "/api/v1/auth/login", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		if got := clientAddressFrom(r, proxies).String(); got != c.want {
			t.Errorf("%s with %q: %s, want %s", c.remote, c.xff, got, c.want)
		}
		if got := clientAddressFrom(r, nil).String(); got != netip.MustParseAddrPort(c.remote).Addr().Unmap().String() {
			t.Errorf("no proxies trusted: %s", got)
		}
	}
}
