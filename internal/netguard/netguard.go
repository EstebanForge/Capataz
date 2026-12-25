package netguard

import (
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

func IsPublicIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 0,
			v4[0] == 10,
			v4[0] == 127,
			v4[0] == 169 && v4[1] == 254,
			v4[0] == 172 && v4[1] >= 16 && v4[1] <= 31,
			v4[0] == 192 && v4[1] == 168,
			v4[0] == 100 && v4[1] >= 64 && v4[1] <= 127,
			v4[0] == 192 && v4[1] == 0 && v4[2] == 0,
			v4[0] == 198 && (v4[1] == 18 || v4[1] == 19),
			v4[0] >= 224:
			return false
		}
		return true
	}
	return !ip.IsLoopback() && !ip.IsMulticast() && !ip.IsUnspecified() &&
		!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsPrivate()
}

// BlockNonPublicIP enforces public-IP-only connections at dial time (after DNS
// resolution) so DNS rebinding cannot reach loopback or RFC1918 addresses.
func BlockNonPublicIP(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return fmt.Errorf("netguard: invalid address %q", address)
	}
	if !IsPublicIP(ip) {
		return fmt.Errorf("netguard: address %q is not allowed", ip)
	}
	return nil
}

func NewPublicHTTPClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   BlockNonPublicIP,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: &http.Transport{DialContext: dialer.DialContext},
	}
}
