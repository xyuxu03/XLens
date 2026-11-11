package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"net/url"
	"sort"
	"strings"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

// EnsureReconProject derives the smallest scope that contains the supplied
// targets and reuses/creates a deterministic project. It is the same model
// the MCP recon_start path uses; the WPS inbound callback reuses it so a
// group message can start a scan without an operator pre-creating a project.
func (s *ProjectService) EnsureReconProject(ctx context.Context, raw []string) (string, bool, error) {
	parsed, skipped := target.Parse(raw)
	if len(parsed) == 0 {
		return "", false, fmt.Errorf("no valid scan targets: %v", skipped)
	}
	var domains, cidrs []string
	seen := map[string]bool{}
	add := func(list *[]string, value string) {
		value = strings.ToLower(strings.TrimSpace(value))
		if value != "" && !seen[value] {
			seen[value] = true
			*list = append(*list, value)
		}
	}
	for _, t := range parsed {
		switch t.Type {
		case model.TargetDomain, model.TargetSubdomain:
			add(&domains, t.Value)
		case model.TargetURL:
			u, err := url.Parse(t.Value)
			if err != nil || u.Hostname() == "" {
				return "", false, fmt.Errorf("invalid URL target %q", t.Value)
			}
			add(&domains, u.Hostname())
		case model.TargetIP:
			ip := net.ParseIP(t.Value)
			if ip == nil {
				return "", false, fmt.Errorf("invalid IP target %q", t.Value)
			}
			if ip.To4() != nil {
				add(&cidrs, t.Value+"/32")
			} else {
				add(&cidrs, t.Value+"/128")
			}
		case model.TargetCIDR:
			add(&cidrs, t.Value)
		default:
			return "", false, fmt.Errorf("target %q requires an explicit project scope", t.Value)
		}
	}
	sort.Strings(domains)
	sort.Strings(cidrs)
	digest := sha256.Sum256([]byte(strings.Join(append(domains, cidrs...), "\n")))
	name := "recon-" + hex.EncodeToString(digest[:])[:10]
	projects, err := s.List(ctx)
	if err != nil {
		return "", false, err
	}
	for _, p := range projects {
		if p.Name == name {
			return p.ID, false, nil
		}
	}
	p, err := s.Create(ctx, CreateProjectRequest{
		Name: name, ScopeDomains: domains, ScopeCIDRs: cidrs,
		EgressPolicy: map[string]any{"deny_private": true, "deny_metadata": true},
	})
	if err != nil {
		return "", false, err
	}
	return p.ID, true, nil
}
