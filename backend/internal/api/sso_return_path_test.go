package api

import "testing"

func TestSSOReturnPathAllowsLocalURLs(t *testing.T) {
	for _, path := range []string{"/", "/tickets/INC1", "/tickets?q=Wi%20Fi#activity"} {
		if got := localPath(path); got != path {
			t.Errorf("localPath(%q) = %q", path, got)
		}
	}
	for _, path := range []string{"", "/api/v1", "/tickets\t", "/tickets\n", "/tickets\r", "/tickets\x00", "/tickets\x7f", "/tickets\\"} {
		if got := localPath(path); got != "/" {
			t.Errorf("localPath(%q) = %q, want /", path, got)
		}
	}
}
