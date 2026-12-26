package gopipe

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"time"
)

// isBlockedIP reports whether ip falls into loopback, link-local (including cloud
// metadata 169.254.169.254), RFC1918 private, ULA, or unspecified ranges.
func isBlockedIP(ip netip.Addr) bool {
	if ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	return false
}

// ssrfSafeDialContext returns a DialContext that resolves hostnames and rejects
// connections to private, loopback, or link-local/metadata IP addresses unless
// allowPrivate is true.
func ssrfSafeDialContext(allowPrivate bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		if allowPrivate {
			return dialer.DialContext(ctx, network, addr)
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		for _, ip := range ips {
			if isBlockedIP(ip.Unmap()) {
				return nil, fmt.Errorf("gopipe: egress blocked to private/reserved address %s", ip)
			}
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("gopipe: host %q resolved to no addresses", host)
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
	}
}
