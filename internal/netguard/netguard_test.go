package netguard

import (
	"net"
	"testing"
)

func TestIsPublicIP(t *testing.T) {
	blocked := []string{
		"0.0.0.0",
		"127.0.0.1",
		"10.0.0.1",
		"172.16.0.1",
		"172.31.255.254",
		"192.168.1.1",
		"169.254.169.254",
		"100.64.0.1",
		"198.18.0.1",
		"224.0.0.1",
		"192.0.2.1",
		"198.51.100.1",
		"203.0.113.1",
		"192.88.99.1",
		"::1",
		"fc00::1",
		"fe80::1",
		"ff02::1",
		"2001:db8::1",
		"64:ff9b::a00:1",
		"2002:a00:1::1",
	}
	for _, raw := range blocked {
		if IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("IsPublicIP(%s) = true, want false", raw)
		}
	}
	if IsPublicIP(nil) {
		t.Error("IsPublicIP(nil) = true, want false")
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"2606:2800:220:1:248:1893:25c8:1946",
	}
	for _, raw := range allowed {
		if !IsPublicIP(net.ParseIP(raw)) {
			t.Errorf("IsPublicIP(%s) = false, want true", raw)
		}
	}
}

func TestBlockNonPublicIP(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:443", "10.0.0.1:80", "169.254.169.254:80", "[::1]:443", "bad-addr"} {
		if err := BlockNonPublicIP("tcp", addr, nil); err == nil {
			t.Errorf("BlockNonPublicIP(%q) = nil, want error", addr)
		}
	}
	if err := BlockNonPublicIP("tcp", "93.184.216.34:443", nil); err != nil {
		t.Errorf("BlockNonPublicIP(public) = %v, want nil", err)
	}
}
