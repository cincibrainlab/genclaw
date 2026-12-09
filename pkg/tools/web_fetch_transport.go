package tools

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

const (
	webFetchMaxBodyBytes         = 2 * 1024 * 1024
	webFetchResponseLimitMessage = "web page exceeds the 2 MiB response limit; web_fetch only reads pages"
)

var (
	errWebFetchDestination = errors.New("web_fetch requires a public internet destination")
	publicIPv6Space        = netip.MustParsePrefix("2000::/3")
	webFetchSpecialRanges  = [...]netip.Prefix{
		netip.MustParsePrefix("0.0.0.0/8"),
		netip.MustParsePrefix("100.64.0.0/10"),
		netip.MustParsePrefix("192.0.0.0/24"),
		netip.MustParsePrefix("192.0.2.0/24"),
		netip.MustParsePrefix("192.88.99.0/24"),
		netip.MustParsePrefix("198.18.0.0/15"),
		netip.MustParsePrefix("198.51.100.0/24"),
		netip.MustParsePrefix("203.0.113.0/24"),
		netip.MustParsePrefix("240.0.0.0/4"),
		netip.MustParsePrefix("2001::/23"),
		netip.MustParsePrefix("2001:db8::/32"),
		netip.MustParsePrefix("2002::/16"),
		netip.MustParsePrefix("3fff::/20"),
	}
)

func newWebFetchClient() *http.Client {
	dialer := &net.Dialer{Timeout: 15 * time.Second}
	return &http.Client{
		Timeout: 60 * time.Second,
		Transport: &http.Transport{
			DialContext:            webFetchDialer(net.DefaultResolver.LookupNetIP, dialer.DialContext),
			IdleConnTimeout:        30 * time.Second,
			MaxIdleConns:           10,
			MaxResponseHeaderBytes: 64 * 1024,
			TLSHandshakeTimeout:    15 * time.Second,
			ForceAttemptHTTP2:      true,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("stopped after 5 redirects")
			}
			return validateWebFetchURL(req.URL)
		},
	}
}

func validateWebFetchURL(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("only http/https URLs are allowed")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("missing domain in URL")
	}
	if u.User != nil {
		return errors.New("credentials in web_fetch URLs are not allowed")
	}
	if ip, err := netip.ParseAddr(host); err == nil && !isPublicWebFetchAddress(ip) {
		return errWebFetchDestination
	}
	return nil
}

func isPublicWebFetchAddress(ip netip.Addr) bool {
	if ip.Zone() != "" {
		return false
	}
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || (ip.Is6() && !publicIPv6Space.Contains(ip)) {
		return false
	}
	for _, special := range webFetchSpecialRanges {
		if special.Contains(ip) {
			return false
		}
	}
	return true
}

func webFetchDialer(
	lookup func(context.Context, string, string) ([]netip.Addr, error),
	dial func(context.Context, string, string) (net.Conn, error),
) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		addresses, err := lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		// Resolve once, reject mixed answers, then dial only checked numeric
		// addresses. The HTTP transport retains the hostname for TLS and Host.
		if len(addresses) == 0 {
			return nil, errWebFetchDestination
		}
		for _, ip := range addresses {
			if !isPublicWebFetchAddress(ip) {
				return nil, errWebFetchDestination
			}
		}
		for _, ip := range addresses {
			var conn net.Conn
			conn, err = dial(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
			if err == nil {
				return conn, nil
			}
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
		}
		return nil, err
	}
}
