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
		return marshal1(model.PortRecord{IP: r.IP, Host: r.Host, Port: r.Port, Proto: r.Proto, TLS: r.TLS})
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
		forms := make([]model.CrawlForm, 0, len(r.Forms))
		for _, form := range r.Forms {
			forms = append(forms, model.CrawlForm{
				Method: form.Method, Action: form.Action, Enctype: form.Enctype, Parameters: form.Parameters,
			})
		}
		return marshal1(model.CrawlRecord{URL: r.URL, Method: r.Method, StatusCode: r.StatusCode, Forms: forms})
	case "api_extract":
		if r, ok := result.(capability.ExtractCandidate); ok {
			return marshal1(model.EndpointRecord{
				Method: r.Method, URL: r.URL, Source: r.Source, Confidence: r.Confidence,
			})
		}
		if r, ok := result.(capability.JSDocumentResult); ok {
			// Body is json:"-"; the stage record carries the content address,
			// parser coverage and provenance, never the raw source.
			return marshal1(r)
		}
		return nil
	case "secret_extract":
		r := result.(capability.SecretResult)
		return marshal1(model.SecretRecord{
			Kind: r.Kind, Value: r.Value, From: r.From, Context: r.Context,
			Confidence: r.Confidence, Risk: r.Risk,
		})
	case "domain_extract":
		r := result.(capability.DomainResult)
		return marshal1(model.DomainRecord{Host: r.Host, From: r.From})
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
	case "service_fingerprint":
		r := result.(capability.FingerprintResult)
		return marshal1(model.ServiceRecord{
			IP: r.IP, Port: r.Port, Protocol: r.Protocol,
			Transport: r.Transport, TLS: r.TLS, Version: r.Version, Banner: r.Banner,
		})
	case "generate":
		s, ok := result.(string)
		if !ok {
			return nil
		}
		return marshal1(model.SubdomainRecord{Host: s, Source: "generate"})
	case "url_history":
		r, ok := result.(capability.URLHistoryRecord)
		if !ok {
			return nil
		}
		return marshal1(model.ArchiveRecord{
			URL: r.Normalized, Original: r.Original, Host: r.Host,
			Source: r.Source, Timestamp: r.Timestamp, Status: r.Status, MimeType: r.MimeType,
		})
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
