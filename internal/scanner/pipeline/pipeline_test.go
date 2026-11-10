package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

func encode[T any](t *testing.T, v T) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return b
}

func runConverter[T any](t *testing.T, name string, in []json.RawMessage) []T {
	t.Helper()
	cv, ok := ConverterByName(name)
	require.True(t, ok, "converter %s", name)
	out, err := cv.Fn(in)
	require.NoError(t, err)
	res, err := decodeAll[T](out)
	require.NoError(t, err)
	return res
}

func TestSchemesForPort(t *testing.T) {
	require.Equal(t, []string{"http"}, SchemesForPort(80, false))
	require.Equal(t, []string{"http"}, SchemesForPort(8080, false))
	require.Equal(t, []string{"https"}, SchemesForPort(443, false))
	require.Equal(t, []string{"https"}, SchemesForPort(8443, false))
	require.Equal(t, []string{"https"}, SchemesForPort(22, true))
	require.Equal(t, []string{"http", "https"}, SchemesForPort(9000, false))
}

func TestPortRecordsToProbeTargets(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 80}),
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 443}),
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 8080}),
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 9100}),
		encode(t, model.PortRecord{IP: "2001:db8::1", Port: 443}),
	}
	got := runConverter[model.ProbeTarget](t, "port_records_to_probe_targets", in)
	urls := make([]string, 0, len(got))
	for _, p := range got {
		urls = append(urls, p.URL)
	}
	require.Contains(t, urls, "http://1.2.3.4")
	require.Contains(t, urls, "https://1.2.3.4")
	require.Contains(t, urls, "http://1.2.3.4:8080")
	require.Contains(t, urls, "http://1.2.3.4:9100")
	require.Contains(t, urls, "https://1.2.3.4:9100")
	require.Contains(t, urls, "https://[2001:db8::1]")
}

func TestPortRecordsToTLSHosts(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 80}),
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 443}),
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 25, TLS: true}),
		encode(t, model.PortRecord{IP: "1.2.3.4", Port: 8080}),
	}
	got := runConverter[model.TLSHost](t, "port_records_to_tls_hosts", in)
	require.Len(t, got, 2)
	require.Equal(t, model.TLSHost{Host: "1.2.3.4", Port: 443}, got[0])
	require.Equal(t, model.TLSHost{Host: "1.2.3.4", Port: 25}, got[1])
}

func TestResolveRecordsToPortTargets(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.ResolveRecord{Name: "a.example.com", IPs: []string{"1.1.1.1", "1.1.1.2"}}),
		encode(t, model.ResolveRecord{Name: "b.example.com"}),
		encode(t, model.ResolveRecord{Name: "c.example.com", IPs: []string{"1.1.1.3"}}),
	}
	got := runConverter[model.PortTarget](t, "resolve_records_to_port_targets", in)
	// The resolved name rides along so probe/TLS stages keep SNI/Host
	// correctness (bare-IP https probes fail on name-vhost deployments).
	require.Equal(t, []model.PortTarget{
		{Host: "1.1.1.1", Name: "a.example.com"},
		{Host: "1.1.1.2", Name: "a.example.com"},
		{Host: "1.1.1.3", Name: "c.example.com"},
	}, got)
}

func TestTargetsToProbeTargets(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.Target{Type: model.TargetURL, Value: "https://x.example.com:8443/a"}),
		encode(t, model.Target{Type: model.TargetDomain, Value: "example.com"}),
		encode(t, model.Target{Type: model.TargetIP, Value: "1.2.3.4"}),
		encode(t, model.Target{Type: model.TargetCIDR, Value: "10.0.0.0/24"}),
	}
	got := runConverter[model.ProbeTarget](t, "targets_to_probe_targets", in)
	urls := make([]string, 0, len(got))
	for _, p := range got {
		urls = append(urls, p.URL)
	}
	require.Contains(t, urls, "https://x.example.com:8443/a")
	require.Contains(t, urls, "http://example.com")
	require.Contains(t, urls, "https://example.com")
	require.Contains(t, urls, "http://1.2.3.4")
	require.Len(t, urls, 5, "cidr targets are not probe targets")
}

func TestTargetsToProbeURLsPreservesOnlyExplicitURLs(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.Target{Type: model.TargetURL, Value: "https://x.example.com:8443/a?id=1"}),
		encode(t, model.Target{Type: model.TargetDomain, Value: "example.com"}),
		encode(t, model.Target{Type: model.TargetIP, Value: "1.2.3.4"}),
	}
	got := runConverter[model.ProbeTarget](t, "targets_to_probe_urls", in)
	require.Equal(t, []model.ProbeTarget{{URL: "https://x.example.com:8443/a?id=1"}}, got)
}

func TestTargetsToResolveNamesFiltersHostnames(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.Target{Type: model.TargetDomain, Value: "example.com"}),
		encode(t, model.Target{Type: model.TargetSubdomain, Value: "a.example.com"}),
		encode(t, model.Target{Type: model.TargetIP, Value: "1.2.3.4"}),
	}
	got := runConverter[model.ResolveName](t, "targets_to_resolve_names", in)
	require.Equal(t, []model.ResolveName{{Name: "example.com"}, {Name: "a.example.com"}}, got)
}

func TestBuiltinTemplatesValidate(t *testing.T) {
	for _, name := range TemplateNames() {
		tmpl, ok := TemplateByName(name)
		require.True(t, ok)
		require.NoError(t, ValidateTemplate(tmpl), "template %s", name)
	}
}

func TestValidateTemplateRejectsBadEdges(t *testing.T) {
	bad := []Template{
		{Name: "x", Stages: []StageTemplate{{Name: "s", Capability: "nope", Inputs: []InputEdge{{From: TargetSetSource}}}}},
		{Name: "x", Stages: []StageTemplate{{Name: "s", Capability: CapResolve, Inputs: []InputEdge{{From: TargetSetSource, Convert: "nope"}}}}},
		{Name: "x", Stages: []StageTemplate{{Name: "s", Capability: CapResolve, Inputs: []InputEdge{{From: TargetSetSource}}}}},
		{Name: "x", Stages: []StageTemplate{{Name: "s", Capability: CapResolve, Inputs: nil}}},
		{Name: "x", Stages: []StageTemplate{
			{Name: "a", Capability: CapResolve, Inputs: []InputEdge{{From: "later"}}},
			{Name: "later", Capability: CapResolve, Inputs: []InputEdge{{From: TargetSetSource, Convert: "targets_to_resolve_names"}}},
		}},
	}
	for i, tmpl := range bad {
		require.Error(t, ValidateTemplate(tmpl), "case %d", i)
	}
}

func TestPhase2CapabilitiesRegistered(t *testing.T) {
	for _, name := range []string{CapBruteforce} {
		info, ok := Capability(name)
		require.True(t, ok, name)
		require.Equal(t, 2, info.Phase, name)
	}
}

func TestResolveRecordsToProbeTargets(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.ResolveRecord{Name: "web.example.com", IPs: []string{"1.2.3.4"}}),
		encode(t, model.ResolveRecord{Name: "dead.example.com"}), // unresolvable: no probe
		encode(t, model.ResolveRecord{Name: "v6.example.com", IPs: []string{"2001:db8::1"}}),
	}
	got := runConverter[model.ProbeTarget](t, "resolve_records_to_probe_targets", in)
	urls := make([]string, 0, len(got))
	for _, p := range got {
		urls = append(urls, p.URL)
	}
	// The no-port-scan web path (ADR 0009): common web ports only.
	require.Equal(t, []string{
		"http://web.example.com",
		"https://web.example.com",
		"http://web.example.com:8080",
		"https://web.example.com:8443",
		"http://web.example.com:2082",
		"https://web.example.com:2083",
		"http://web.example.com:2086",
		"https://web.example.com:2087",
		"http://web.example.com:2096",
		"http://web.example.com:8880",
		"http://v6.example.com",
		"https://v6.example.com",
		"http://v6.example.com:8080",
		"https://v6.example.com:8443",
		"http://v6.example.com:2082",
		"https://v6.example.com:2083",
		"http://v6.example.com:2086",
		"https://v6.example.com:2087",
		"http://v6.example.com:2096",
		"http://v6.example.com:8880",
	}, urls)
}

func TestResolveRecordsToTLSHosts(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.ResolveRecord{Name: "web.example.com", IPs: []string{"1.2.3.4"}}),
		encode(t, model.ResolveRecord{Name: "dead.example.com"}),
	}
	got := runConverter[model.TLSHost](t, "resolve_records_to_tls_hosts", in)
	require.Equal(t, []model.TLSHost{{Host: "web.example.com", Port: 443}}, got)
}
