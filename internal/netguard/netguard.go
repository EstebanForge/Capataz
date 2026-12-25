package netguard

import (
	"fmt"
	"net"
	"net/http"
	"syscall"
	"time"
)

var blockedPrefixes = mustPrefixes(
	// IPv4 special-use ranges not covered by the octet checks.
	"192.0.2.0/24",    // TEST-NET-1
	"198.51.100.0/24", // TEST-NET-2
	"203.0.113.0/24",  // TEST-NET-3
	"192.88.99.0/24",  // 6to4 relay anycast
	// IPv6 ranges that embed or document IPv4 addresses.
	"64:ff9b::/96",  // NAT64
	"2002::/16",     // 6to4
	"2001:db8::/32", // documentation
	"::/96",         // IPv4-compatible
)

func mustPrefixes(raw ...string) []*net.IPNet {
	out := make([]*net.IPNet, 0, len(raw))
	for _, cidr := range raw {
		_, ipnet, err := net.ParseCIDR(cidr)
		if err != nil {
			panic(err)
		}
		out = append(out, ipnet)
	}
	return out
}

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
	} else if !ip.IsLoopback() && !ip.IsMulticast() && !ip.IsUnspecified() &&
		!ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() && !ip.IsPrivate() {
		// continue to prefix checks below
	} else {
		return false
	}
	for _, prefix := range blockedPrefixes {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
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

var publicTransport = func() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   BlockNonPublicIP,
	}
	return &http.Transport{
		DialContext:     dialer.DialContext,
		IdleConnTimeout: 30 * time.Second,
		MaxIdleConns:    16,
	}
}()

func NewPublicHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: publicTransport,
	}
}
