package exec

import (
	"encoding/json"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// toRecord maps a capability result to the strongly typed stage output record
// that downstream stages consume. Capabilities with no downstream consumer
// (e.g. tls_inspect, vuln_scan) return ok=false.
func toRecord(capName string, result any) (json.RawMessage, bool) {
	switch capName {
	case "subdomain":
		r := result.(capability.Subdomain)
		return marshal(model.SubdomainRecord{Host: r.Host, Source: r.Source})
	case "resolve":
		r := result.(capability.ResolveResult)
		return marshal(model.ResolveRecord{Name: r.Name, IPs: r.IPs, CNAME: r.CNAME, Wildcard: r.Wildcard})
	case "port_scan":
		r := result.(capability.PortResult)
		return marshal(model.PortRecord{IP: r.IP, Port: r.Port, Proto: r.Proto, TLS: r.TLS})
	case "http_probe":
		r := result.(capability.ProbeResult)
		return marshal(model.ProbeRecord{
			URL:          r.URL,
			Host:         r.Host,
			StatusCode:   r.StatusCode,
			TLS:          r.TLS != nil,
			Technologies: r.Technologies,
		})
	case "crawl":
		r := result.(capability.CrawlResult)
		return marshal(model.CrawlRecord{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode})
	}
	return nil, false
}

func marshal(v any) (json.RawMessage, bool) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, false
	}
	return b, true
}
