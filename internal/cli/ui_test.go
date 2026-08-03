package cli

import "testing"

func TestValidateUILoopbackHost(t *testing.T) {
	for _, host := range []string{"127.0.0.1", "::1", "[::1]", "localhost", "LOCALHOST"} {
		if err := validateUILoopbackHost(host); err != nil {
			t.Errorf("validateUILoopbackHost(%q) returned %v", host, err)
		}
	}
	for _, host := range []string{"", "0.0.0.0", "192.0.2.10", "example.com"} {
		if err := validateUILoopbackHost(host); err == nil {
			t.Errorf("validateUILoopbackHost(%q) succeeded, want error", host)
		}
	}
}
