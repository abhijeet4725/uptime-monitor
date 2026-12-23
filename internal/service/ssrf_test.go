package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

type fakeResolver struct {
	records map[string][]net.IPAddr
	err     error
}

func (f *fakeResolver) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	if f.err != nil {
		return nil, f.err
	}
	ips, ok := f.records[host]
	if !ok {
		return nil, fmt.Errorf("no such host: %s", host)
	}
	return ips, nil
}

func TestIsBlockedAddr(t *testing.T) {
	tests := []struct {
		name    string
		addr    string
		blocked bool
	}{
		{"ipv4 loopback", "127.0.0.1", true},
		{"ipv6 loopback", "::1", true},
		{"ipv4-mapped ipv6 loopback", "::ffff:127.0.0.1", true},
		{"rfc1918 10.x", "10.0.0.5", true},
		{"rfc1918 172.16.x", "172.16.0.1", true},
		{"rfc1918 192.168.x", "192.168.1.42", true},
		{"ipv6 unique local", "fc00::1", true},
		{"aws metadata link-local", "169.254.169.254", true},
		{"ipv6 link-local", "fe80::1", true},
		{"ipv4-mapped link-local", "::ffff:169.254.169.254", true},
		{"ipv4 unspecified", "0.0.0.0", true},
		{"ipv6 unspecified", "::", true},
		{"multicast", "224.0.0.1", true},
		{"public ipv4", "93.184.216.34", false},
		{"public ipv6", "2606:2800:220:1:248:1893:25c8:1946", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			addr, err := netip.ParseAddr(tc.addr)
			if err != nil {
				t.Fatalf("parse addr %q: %v", tc.addr, err)
			}
			got := isBlockedAddr(addr)
			if got != tc.blocked {
				t.Errorf("isBlockedAddr(%s) = %v, want %v", tc.addr, got, tc.blocked)
			}
		})
	}
}

func TestCheckerSSRFProtection(t *testing.T) {
	// Start a local server so we verify the default checker refuses to connect even when something listens on loopback.
	localSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer localSrv.Close()

	resolver := &fakeResolver{
		records: map[string][]net.IPAddr{
			"localhost":             {{IP: net.ParseIP("127.0.0.1")}},
			"v6local.test":          {{IP: net.ParseIP("::1")}},
			"internal-10.test":      {{IP: net.ParseIP("10.1.2.3")}},
			"internal-192.test":     {{IP: net.ParseIP("192.168.10.20")}},
			"metadata.test":         {{IP: net.ParseIP("169.254.169.254")}},
			"unspecified.test":      {{IP: net.ParseIP("0.0.0.0")}},
			"mixed-dns.test":        {{IP: net.ParseIP("93.184.216.34")}, {IP: net.ParseIP("10.0.0.1")}},
			"public.example.test":   {{IP: net.ParseIP("93.184.216.34")}},
			"redirect-source.test":  {{IP: net.ParseIP("93.184.216.34")}},
			"redirect-blocked.test": {{IP: net.ParseIP("169.254.169.254")}},
		},
	}

	var dialedAddrs []string
	fakeDial := func(_ context.Context, _, address string) (net.Conn, error) {
		dialedAddrs = append(dialedAddrs, address)
		clientConn, serverConn := net.Pipe()
		go func() {
			defer func() { _ = serverConn.Close() }()
			req, err := http.ReadRequest(bufio.NewReader(serverConn))
			if err != nil {
				return
			}
			var rawResp string
			if req.Host == "redirect-source.test" {
				rawResp = "HTTP/1.1 302 Found\r\nLocation: http://redirect-blocked.test/latest/meta-data/\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
			} else {
				rawResp = "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"
			}
			_, _ = io.WriteString(serverConn, rawResp)
		}()
		return clientConn, nil
	}

	tests := []struct {
		name           string
		url            string
		wantUp         bool
		wantErrContain string
		wantDialedIP   string
		wantNoDial     bool
	}{
		{
			name:           "loopback httptest server",
			url:            localSrv.URL,
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "localhost hostname",
			url:            "http://localhost/health",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "ipv6 loopback hostname",
			url:            "http://v6local.test/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "private 10.x",
			url:            "http://internal-10.test/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "private 192.168.x",
			url:            "http://internal-192.test/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "link-local metadata 169.254.169.254 literal",
			url:            "http://169.254.169.254/latest/meta-data/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "link-local metadata hostname",
			url:            "http://metadata.test/latest/meta-data/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "unspecified 0.0.0.0",
			url:            "http://unspecified.test/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "mixed public and private DNS records",
			url:            "http://mixed-dns.test/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantNoDial:     true,
		},
		{
			name:           "redirect to blocked metadata host",
			url:            "http://redirect-source.test/",
			wantUp:         false,
			wantErrContain: ErrBlockedAddress.Error(),
			wantDialedIP:   "93.184.216.34:80",
		},
		{
			name:         "normal public host succeeds and dials pinned IP",
			url:          "http://public.example.test/",
			wantUp:       true,
			wantDialedIP: "93.184.216.34:80",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dialedAddrs = nil
			checker := NewChecker(nil, nil, nil, CheckerConfig{
				Timeout:  2 * time.Second,
				PoolSize: 1,
			}, WithResolver(resolver), withDialFunc(fakeDial))

			res := checker.CheckURL(context.Background(), tc.url)
			if res.IsUp != tc.wantUp {
				t.Fatalf("IsUp = %v, want %v (err=%v)", res.IsUp, tc.wantUp, derefString(res.Error))
			}
			if tc.wantErrContain != "" {
				if res.Error == nil || !strings.Contains(*res.Error, tc.wantErrContain) {
					t.Fatalf("Error = %q, want substring %q", derefString(res.Error), tc.wantErrContain)
				}
			}
			if tc.wantNoDial && len(dialedAddrs) != 0 {
				t.Fatalf("expected no dial attempts, got %v", dialedAddrs)
			}
			if tc.wantDialedIP != "" {
				if len(dialedAddrs) != 1 || dialedAddrs[0] != tc.wantDialedIP {
					t.Fatalf("dialedAddrs = %v, want [%s]", dialedAddrs, tc.wantDialedIP)
				}
			}
		})
	}
}

func TestCheckerSSRFBlocksDNSRebinding(t *testing.T) {
	// First call returns public IP, second call returns loopback.
	// Because ssrfDialContext dials the validated IP directly, the dial must never hit 127.0.0.1.
	calls := 0
	rebindingResolver := &dynamicResolver{
		fn: func(_ context.Context, _ string) ([]net.IPAddr, error) {
			calls++
			if calls == 1 {
				return []net.IPAddr{{IP: net.ParseIP("93.184.216.34")}}, nil
			}
			return []net.IPAddr{{IP: net.ParseIP("127.0.0.1")}}, nil
		},
	}

	var dialedAddrs []string
	fakeDial := func(_ context.Context, _, address string) (net.Conn, error) {
		dialedAddrs = append(dialedAddrs, address)
		return nil, errors.New("stop after recording dialed ip")
	}

	checker := NewChecker(nil, nil, nil, CheckerConfig{
		Timeout:  2 * time.Second,
		PoolSize: 1,
	}, WithResolver(rebindingResolver), withDialFunc(fakeDial))

	// First check resolves to public IP and dials that exact IP (never re-resolving).
	_ = checker.CheckURL(context.Background(), "http://rebind.test/")
	if len(dialedAddrs) != 1 || dialedAddrs[0] != "93.184.216.34:80" {
		t.Fatalf("first check dialed %v, want [93.184.216.34:80]", dialedAddrs)
	}
	if calls != 1 {
		t.Fatalf("expected exactly 1 DNS lookup per check, got %d", calls)
	}

	// Second check resolves to 127.0.0.1 and is blocked before dialing.
	dialedAddrs = nil
	res := checker.CheckURL(context.Background(), "http://rebind.test/")
	if res.IsUp || res.Error == nil || !strings.Contains(*res.Error, ErrBlockedAddress.Error()) {
		t.Fatalf("second check should be blocked, got isUp=%v err=%q", res.IsUp, derefString(res.Error))
	}
	if len(dialedAddrs) != 0 {
		t.Fatalf("second check should not dial, got %v", dialedAddrs)
	}
}

type dynamicResolver struct {
	fn func(ctx context.Context, host string) ([]net.IPAddr, error)
}

func (d *dynamicResolver) LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error) {
	return d.fn(ctx, host)
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
