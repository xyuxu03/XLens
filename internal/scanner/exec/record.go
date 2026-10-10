package exec

import (
	"encoding/json"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
)

// toRecords maps a capability result to the strongly typed stage output
// records downstream stages consume (the record kind matches the capability
// Contract.Output). Terminal-only capabilities return nil.
func toRecords(capName string, result any) []json.RawMessage {
	switch capName {
	case "subdomain":
		r := result.(capability.Subdomain)
		return marshal1(model.SubdomainRecord{Host: r.Host, Source: r.Source})
	case "resolve":
		r := result.(capability.ResolveResult)
		return marshal1(model.ResolveRecord{Name: r.Name, IPs: r.IPs, CNAME: r.CNAME, Wildcard: r.Wildcard})
	case "port_scan":
		r := result.(capability.PortResult)
		return marshal1(model.PortRecord{IP: r.IP, Port: r.Port, Proto: r.Proto, TLS: r.TLS})
	case "http_probe":
		r := result.(capability.ProbeResult)
		return marshal1(model.ProbeRecord{
			URL:          r.URL,
			Host:         r.Host,
			StatusCode:   r.StatusCode,
			TLS:          r.TLS != nil,
			Technologies: r.Technologies,
		})
	case "crawl":
		r := result.(capability.CrawlResult)
		return marshal1(model.CrawlRecord{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode})
	case "domain_extract":
		r := result.(capability.DomainResult)
		return marshal1(model.DomainRecord{Host: r.Host, From: r.From})
	case "traffic_capture":
		// Two views share the sink (ADR 0013): the crawler's link
		// discovery and the MITM-observed exchange — both reduce to
		// crawl_records for downstream api_extract.
		switch r := result.(type) {
		case capability.CrawlResult:
			return marshal1(model.CrawlRecord{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode})
		case capability.CapturedRequest:
			return marshal1(model.CrawlRecord{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode})
		default:
			return nil
		}
	case "tls_inspect":
		r := result.(capability.TLSResult)
		return marshal1(model.TLSRecord{
			Host:        r.Host,
			IP:          r.IP,
			Port:        r.Port,
			CN:          r.CN,
			SANs:        r.SANs,
			Fingerprint: r.FingerprintSHA256,
		})
	case "asn_resolve":
		r := result.(capability.ASNRecord)
		out := make([]json.RawMessage, 0, len(r.Prefixes))
		for _, p := range r.Prefixes {
			out = append(out, mustMarshal(model.CIDRTarget{CIDR: p}))
		}
		return out
	case "generate":
		s, ok := result.(string)
		if !ok {
			return nil
		}
		return marshal1(model.SubdomainRecord{Host: s, Source: "generate"})
	}
	return nil
}

func marshal1(v any) []json.RawMessage {
	return []json.RawMessage{mustMarshal(v)}
}

func mustMarshal(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}
