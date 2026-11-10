package policy

import "strings"

// Port preset names.
const (
	PortPresetCommon  = "common"
	PortPresetTop1000 = "top-1000"
	PortPresetFull    = "full"
	PortPresetCustom  = "custom"
)

// CommonPorts is the curated red-team-focused port set (~75): web, remote
// access, databases, middleware/admin consoles, mail, AD/SMB, K8s/Docker and
// other frequently exposed services. It is the default for the `common` port
// preset so the network/full discovery strategies cover real attack surface
// out of the box instead of naabu's built-in 80,443 fallback.
//
// Organized by service family for readability; order does not matter to naabu.
var CommonPorts = []int{
	// web
	80, 443, 8000, 8080, 8443, 8888, 9000, 7001, 7080, 8161,
	// Cloudflare / CDN alternate HTTP(S) ports used by ARL's web coverage.
	2082, 2083, 2086, 2087, 2096, 8880,
	// remote access
	22, 23, 3389, 5900, 5901, 5985, 5986,
	// databases
	1433, 1521, 3306, 5432, 6379, 9200, 9300, 11211, 27017, 9042, 8529, 5984, 8411,
	// middleware / admin consoles
	9090, 15672, 8500, 2375, 2379, 4444, 5601, 9418, 8983, 9001,
	// mail
	25, 465, 587, 110, 995, 143, 993,
	// AD / SMB / LDAP / Kerberos / DNS
	53, 88, 135, 137, 138, 139, 389, 445, 636, 3268, 3269,
	// container / orchestration
	6443, 10250, 10255, 2377, 4244,
	// other commonly exposed
	21, 69, 161, 162, 873, 2049, 5000, 5555, 8086, 8088, 17500,
}

// commonPortsString is the comma-joined form reused across presets/config.
var commonPortsString = joinPorts(CommonPorts)

// joinPorts builds a naabu-compatible comma-separated port list.
func joinPorts(ports []int) string {
	parts := make([]string, 0, len(ports))
	seen := make(map[int]struct{}, len(ports))
	for _, p := range ports {
		if p <= 0 || p > 65535 {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		parts = append(parts, itoa(p))
	}
	return strings.Join(parts, ",")
}

// itoa is a dependency-free int->string to keep this package stdlib-only.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// ResolvePortPreset turns the configured port selection into the (ports,
// topPorts) pair naabu accepts. The resolution order is:
//  1. explicit ports (custom preset, or any non-empty Ports override)
//  2. explicit topPorts (top-1000/full naabu shorthand)
//  3. the preset's own default
//
// The `common` preset returns the curated CommonPorts list; `top-1000` and
// `full` return the naabu shorthand "top-1000" / "full" via the TopPorts field;
// `custom` with no explicit ports falls back to common (a safe default so an
// unconfigured custom preset still scans something useful).
func ResolvePortPreset(preset, ports, topPorts string) (string, string) {
	if ports != "" {
		return ports, ""
	}
	if topPorts != "" {
		return "", topPorts
	}
	switch strings.ToLower(strings.TrimSpace(preset)) {
	case PortPresetTop1000:
		return "", "top-1000"
	case PortPresetFull:
		return "", "full"
	case PortPresetCustom:
		// custom with no explicit ports: fall back to common so the scan
		// is never empty (defense against a misconfigured custom preset).
		return commonPortsString, ""
	case PortPresetCommon, "":
		return commonPortsString, ""
	default:
		return commonPortsString, ""
	}
}

// CommonPortsString returns the curated common port list as a naabu-compatible
// comma-separated string (exposed for config defaults / presets / tests).
func CommonPortsString() string { return commonPortsString }
