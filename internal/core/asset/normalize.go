package asset

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/idna"
)

var ErrInvalidValue = errors.New("invalid asset value")

func Normalize(typ Type, raw string) (string, error) {
	switch typ {
	case TypeDomain, TypeSubdomain:
		v, err := NormalizeFQDN(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v, nil
	case TypeIP:
		v, err := NormalizeIP(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v.String(), nil
	case TypeCIDR:
		v, err := NormalizeCIDR(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v.String(), nil
	case TypePort:
		v, err := NormalizePort(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v, nil
	case TypeService:
		v, err := NormalizeService(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v, nil
	case TypeURL:
		v, err := NormalizeURL(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v, nil
	case TypeTechnology, TypeCDN, TypeWAF:
		v := strings.ToLower(strings.TrimSpace(raw))
		if v == "" {
			return "", fmt.Errorf("%w: %s %q", ErrInvalidValue, typ, raw)
		}
		return v, nil
	case TypeCertificate:
		v := strings.ToLower(strings.TrimSpace(raw))
		if len(v) != 64 {
			return "", fmt.Errorf("%w: certificate %q: want 64 hex chars", ErrInvalidValue, raw)
		}
		for _, c := range v {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return "", fmt.Errorf("%w: certificate %q: not hex", ErrInvalidValue, raw)
			}
		}
		return v, nil
	case TypeASN:
		v, err := NormalizeASN(raw)
		if err != nil {
			return "", fmt.Errorf("%w: %s %q: %w", ErrInvalidValue, typ, raw, err)
		}
		return v, nil
	case TypeVulnerability:
		parts := strings.SplitN(strings.TrimSpace(raw), "@", 2)
		if len(parts) != 2 {
			return "", fmt.Errorf("%w: vulnerability %q: want template@target", ErrInvalidValue, raw)
		}
		tmpl := strings.ToLower(strings.TrimSpace(parts[0]))
		target := strings.ToLower(strings.TrimSpace(parts[1]))
		if tmpl == "" || target == "" {
			return "", fmt.Errorf("%w: vulnerability %q", ErrInvalidValue, raw)
		}
		return tmpl + "@" + target, nil
	case TypeEndpoint:
		raw = strings.TrimSpace(raw)
		method, rest, ok := strings.Cut(raw, " ")
		if !ok {
			return "", fmt.Errorf("%w: endpoint %q: want \"METHOD URL\"", ErrInvalidValue, raw)
		}
		method = strings.ToUpper(strings.TrimSpace(method))
		u, err := NormalizeURL(rest)
		if err != nil || method == "" {
			return "", fmt.Errorf("%w: endpoint %q: %w", ErrInvalidValue, raw, err)
		}
		return method + " " + u, nil
	case TypeWebApp:
		v, err := NormalizeOrigin(raw)
		if err != nil {
			return "", fmt.Errorf("%w: webapp %q: %w", ErrInvalidValue, raw, err)
		}
		return v, nil
	case TypeSecret:
		v := strings.TrimSpace(raw)
		if v == "" || len(v) > 512 {
			return "", fmt.Errorf("%w: secret %q", ErrInvalidValue, raw)
		}
		return v, nil
	}
	return "", fmt.Errorf("%w: unknown type %q", ErrInvalidValue, typ)
}

// NormalizeOrigin returns the canonical origin of a web application:
// scheme://host[:port] with no path/query/fragment. Inputs without a scheme
// default to http.
func NormalizeOrigin(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("empty origin")
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return "", errors.New("not a valid origin")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("bad scheme %q", scheme)
	}
	host := u.Hostname()
	var ip netip.Addr
	hostIsIP := false
	if v, err := NormalizeIP(host); err == nil {
		ip = v
		host = v.String()
		hostIsIP = true
	} else {
		h, err := idna.Lookup.ToASCII(strings.ToLower(host))
		if err != nil {
			return "", err
		}
		if !strings.Contains(h, ".") {
			return "", errors.New("host is not a fqdn")
		}
		host = h
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
			return "", fmt.Errorf("bad port %q", port)
		}
	}
	var sb strings.Builder
	sb.WriteString(scheme)
	sb.WriteString("://")
	if hostIsIP && ip.Is6() {
		sb.WriteString("[")
		sb.WriteString(host)
		sb.WriteString("]")
	} else {
		sb.WriteString(host)
	}
	if port != "" {
		sb.WriteString(":")
		sb.WriteString(port)
	}
	return sb.String(), nil
}

func NormalizeFQDN(raw string) (string, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.TrimSuffix(s, ".")
	if s == "" {
		return "", errors.New("empty domain")
	}
	s, err := idna.Lookup.ToASCII(s)
	if err != nil {
		return "", err
	}
	if _, err := netip.ParseAddr(s); err == nil {
		return "", errors.New("looks like an ip address")
	}
	labels := strings.Split(s, ".")
	for _, label := range labels {
		if label == "" {
			return "", errors.New("empty label")
		}
	}
	if !strings.Contains(s, ".") {
		return "", errors.New("not a fqdn")
	}
	if allDigits(labels[len(labels)-1]) {
		return "", errors.New("numeric tld")
	}
	return s, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func NormalizeIP(raw string) (netip.Addr, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return netip.Addr{}, err
	}
	return ip.Unmap(), nil
}

func NormalizeCIDR(raw string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(strings.TrimSpace(raw))
	if err != nil {
		return netip.Prefix{}, err
	}
	addr := p.Addr()
	bits := p.Bits()
	if addr.Is4In6() {
		addr = addr.Unmap()
		bits -= 96
		if bits < 0 {
			return netip.Prefix{}, fmt.Errorf("bad prefix bits %d for mapped ipv4", p.Bits())
		}
	}
	return netip.PrefixFrom(addr, bits).Masked(), nil
}

func NormalizePort(raw string) (string, error) {
	parts := strings.Split(strings.TrimSpace(raw), "/")
	if len(parts) != 2 && len(parts) != 3 {
		return "", fmt.Errorf("want ip/port[/proto]")
	}
	ip, err := NormalizeIP(parts[0])
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(parts[1])
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("bad port %q", parts[1])
	}
	proto := "tcp"
	if len(parts) == 3 {
		proto = strings.ToLower(parts[2])
	}
	if proto != "tcp" && proto != "udp" {
		return "", fmt.Errorf("bad proto %q", proto)
	}
	return fmt.Sprintf("%s/%d/%s", ip.String(), port, proto), nil
}

func NormalizeService(raw string) (string, error) {
	parts := strings.Split(strings.TrimSpace(raw), "/")
	if len(parts) != 3 {
		return "", fmt.Errorf("want ip/port/protocol")
	}
	ip, err := NormalizeIP(parts[0])
	if err != nil {
		return "", err
	}
	port, err := strconv.Atoi(parts[1])
	if err != nil || port < 1 || port > 65535 {
		return "", fmt.Errorf("bad port %q", parts[1])
	}
	// The protocol segment covers http/https (from http_probe) and the
	// non-HTTP services identified by the service_fingerprint capability
	// (ssh, mysql, redis, ...). Lowercase letters, digits and separators,
	// bounded like a scheme name.
	scheme := strings.ToLower(parts[2])
	if !isProtocolName(scheme) {
		return "", fmt.Errorf("bad protocol %q", parts[2])
	}
	return fmt.Sprintf("%s/%d/%s", ip.String(), port, scheme), nil
}

// isProtocolName accepts lowercase protocol identifiers (http, https, ssh,
// mysql, smtps, ...): a leading letter, then letters/digits/+.- up to 16.
func isProtocolName(s string) bool {
	if s == "" || len(s) > 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9' && i > 0:
		case (c == '+' || c == '.' || c == '-') && i > 0:
		default:
			return false
		}
	}
	return true
}

func NormalizeURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", err
	}
	if u.Scheme == "" || u.Host == "" {
		return "", errors.New("not an absolute url")
	}
	scheme := strings.ToLower(u.Scheme)
	host := u.Hostname()
	var ip netip.Addr
	hostIsIP := false
	if v, err := NormalizeIP(host); err == nil {
		ip = v
		host = v.String()
		hostIsIP = true
	} else {
		h, err := idna.Lookup.ToASCII(strings.ToLower(host))
		if err != nil {
			return "", err
		}
		host = h
	}
	port := u.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		if p, err := strconv.Atoi(port); err != nil || p < 1 || p > 65535 {
			return "", fmt.Errorf("bad port %q", port)
		}
	}
	path := u.Path
	if path == "" {
		path = "/"
	}
	var sb strings.Builder
	sb.WriteString(scheme)
	sb.WriteString("://")
	if hostIsIP && ip.Is6() {
		sb.WriteString("[")
		sb.WriteString(host)
		sb.WriteString("]")
	} else {
		sb.WriteString(host)
	}
	if port != "" {
		sb.WriteString(":")
		sb.WriteString(port)
	}
	sb.WriteString(path)
	if u.RawQuery != "" {
		sb.WriteString("?")
		sb.WriteString(u.RawQuery)
	}
	return sb.String(), nil
}

func NormalizeASN(raw string) (string, error) {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.TrimPrefix(s, "AS")
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil || n == 0 {
		return "", fmt.Errorf("bad asn %q", raw)
	}
	return fmt.Sprintf("AS%d", n), nil
}

func ExtractIP(value string) (netip.Addr, bool) {
	parts := strings.SplitN(value, "/", 2)
	if len(parts) == 0 {
		return netip.Addr{}, false
	}
	ip, err := NormalizeIP(parts[0])
	if err != nil {
		return netip.Addr{}, false
	}
	return ip, true
}
