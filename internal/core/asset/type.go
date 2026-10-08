package asset

type Type string

const (
	TypeDomain        Type = "domain"
	TypeSubdomain     Type = "subdomain"
	TypeIP            Type = "ip"
	TypeCIDR          Type = "cidr"
	TypePort          Type = "port"
	TypeService       Type = "service"
	TypeURL           Type = "url"
	TypeTechnology    Type = "technology"
	TypeCertificate   Type = "certificate"
	TypeASN           Type = "asn"
	TypeCDN           Type = "cdn"
	TypeWAF           Type = "waf"
	TypeVulnerability Type = "vulnerability"
	TypeEndpoint      Type = "endpoint"
	TypeWebApp        Type = "webapp"
	TypeSecret        Type = "secret"
)

func (t Type) Valid() bool {
	switch t {
	case TypeDomain, TypeSubdomain, TypeIP, TypeCIDR, TypePort, TypeService,
		TypeURL, TypeTechnology, TypeCertificate, TypeASN, TypeCDN, TypeWAF,
		TypeVulnerability, TypeEndpoint, TypeWebApp, TypeSecret:
		return true
	}
	return false
}

type Relation string

const (
	RelSubdomainOf Relation = "subdomain_of"
	RelCnamesTo    Relation = "cnames_to"
	RelResolvesTo  Relation = "resolves_to"
	RelBindsOn     Relation = "binds_on"
	RelListensOn   Relation = "listens_on"
	RelServedBy    Relation = "served_by"
	RelBelongsTo   Relation = "belongs_to"
	RelUsesTech    Relation = "uses_tech"
	RelHasVuln     Relation = "has_vuln"
	RelIssuedFor   Relation = "issued_for"
	RelAnnouncedBy Relation = "announced_by"
	RelProtectedBy Relation = "protected_by"
	RelRedirectsTo Relation = "redirects_to"
)

func (r Relation) Valid() bool {
	switch r {
	case RelSubdomainOf, RelCnamesTo, RelResolvesTo, RelBindsOn, RelListensOn,
		RelServedBy, RelBelongsTo, RelUsesTech, RelHasVuln, RelIssuedFor,
		RelAnnouncedBy, RelProtectedBy, RelRedirectsTo:
		return true
	}
	return false
}
