package intel

import (
	"context"
	"strings"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/service/contract"
)

// ProfileService aggregates per-subject asset views (architecture §10.4).
// The M4 implementation composes the existing asset store queries; it does
// not introduce a new storage engine.
type ProfileService struct {
	assets asset.QueryStore
}

// NewProfileService builds a ProfileService.
func NewProfileService(queries asset.QueryStore) *ProfileService {
	return &ProfileService{assets: queries}
}

// Profile is the generic shape returned by the five profile queries: the
// subject and the assets grouped by type.
type Profile struct {
	Subject         string         `json:"subject"`
	Subdomains      []*asset.Asset `json:"subdomains,omitempty"`
	IPs             []*asset.Asset `json:"ips,omitempty"`
	Ports           []*asset.Asset `json:"ports,omitempty"`
	Services        []*asset.Asset `json:"services,omitempty"`
	URLs            []*asset.Asset `json:"urls,omitempty"`
	WebApps         []*asset.Asset `json:"webapps,omitempty"`
	Technologies    []*asset.Asset `json:"technologies,omitempty"`
	Certificates    []*asset.Asset `json:"certificates,omitempty"`
	ASNs            []*asset.Asset `json:"asns,omitempty"`
	CDNs            []*asset.Asset `json:"cdns,omitempty"`
	Vulnerabilities []*asset.Asset `json:"vulnerabilities,omitempty"`
	Other           []*asset.Asset `json:"other,omitempty"`
}

// collect gathers project assets whose value matches the subject and groups
// them by type.
func (s *ProfileService) collect(ctx context.Context, projectID, subject string, limit int) (*Profile, error) {
	if limit <= 0 {
		limit = 500
	}
	matches, err := s.assets.ListAssets(ctx, asset.AssetQuery{ProjectID: projectID, Search: subject, Limit: limit})
	if err != nil {
		return nil, err
	}
	p := &Profile{Subject: subject}
	for _, a := range matches {
		switch a.Type {
		case asset.TypeSubdomain, asset.TypeDomain:
			p.Subdomains = append(p.Subdomains, a)
		case asset.TypeIP:
			p.IPs = append(p.IPs, a)
		case asset.TypePort:
			p.Ports = append(p.Ports, a)
		case asset.TypeService:
			p.Services = append(p.Services, a)
		case asset.TypeURL:
			p.URLs = append(p.URLs, a)
		case asset.TypeWebApp:
			p.WebApps = append(p.WebApps, a)
		case asset.TypeTechnology:
			p.Technologies = append(p.Technologies, a)
		case asset.TypeCertificate:
			p.Certificates = append(p.Certificates, a)
		case asset.TypeASN:
			p.ASNs = append(p.ASNs, a)
		case asset.TypeCDN:
			p.CDNs = append(p.CDNs, a)
		case asset.TypeVulnerability:
			p.Vulnerabilities = append(p.Vulnerabilities, a)
		default:
			p.Other = append(p.Other, a)
		}
	}
	return p, nil
}

// DomainProfile returns the asset picture around a root domain.
func (s *ProfileService) DomainProfile(ctx context.Context, projectID, root string, limit int) (*Profile, error) {
	if root = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(root), ".")); root == "" {
		return nil, contract.Invalid("root is required")
	}
	return s.collect(ctx, projectID, root, limit)
}

// IPProfile returns the asset picture around an IP.
func (s *ProfileService) IPProfile(ctx context.Context, projectID, ip string, limit int) (*Profile, error) {
	if strings.TrimSpace(ip) == "" {
		return nil, contract.Invalid("ip is required")
	}
	return s.collect(ctx, projectID, ip, limit)
}

// CIDRProfile returns the asset picture around a CIDR prefix.
func (s *ProfileService) CIDRProfile(ctx context.Context, projectID, cidr string, limit int) (*Profile, error) {
	if strings.TrimSpace(cidr) == "" {
		return nil, contract.Invalid("cidr is required")
	}
	return s.collect(ctx, projectID, cidr, limit)
}

// WebAppProfile returns the asset picture around a web app origin.
func (s *ProfileService) WebAppProfile(ctx context.Context, projectID, origin string, limit int) (*Profile, error) {
	if strings.TrimSpace(origin) == "" {
		return nil, contract.Invalid("origin is required")
	}
	return s.collect(ctx, projectID, origin, limit)
}

// ServiceProfile returns the asset picture around a service (ip/port/scheme).
func (s *ProfileService) ServiceProfile(ctx context.Context, projectID, svc string, limit int) (*Profile, error) {
	host, _, _ := strings.Cut(svc, "/")
	if host == "" {
		host = svc
	}
	if strings.TrimSpace(host) == "" {
		return nil, contract.Invalid("service is required")
	}
	return s.collect(ctx, projectID, host, limit)
}
