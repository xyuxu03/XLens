package planner

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// DefaultShardSize is the maximum number of addresses per CIDR shard.
const DefaultShardSize = 65536

// maxShards bounds sharding of a single prefix to avoid absurd Split sizes.
const maxShards = 1 << 20

// satInt64 saturates a uint64 address count into int64 (IPv6 /0 would overflow).
func satInt64(n uint64) int64 {
	if n > math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(n)
}

// ExpansionEstimate is produced before any scan is created (ADR 0004 §8.7).
type ExpansionEstimate struct {
	Targets     int           `json:"targets"`
	Addresses   int64         `json:"addresses"`
	Prefixes    int           `json:"prefixes"`
	RequiresASN bool          `json:"requires_asn"`
	EstDuration time.Duration `json:"est_duration"`
	Exceeds     bool          `json:"exceeds"`
	Reasons     []string      `json:"reasons,omitempty"`
}

// RequiresConfirmation reports whether the caller must pass Confirm before a
// scan may be created.
func (e *ExpansionEstimate) RequiresConfirmation() bool {
	return e != nil && (e.Exceeds || e.RequiresASN)
}

// Estimate sizes a target list against the policy expansion budget. cidrTool
// supplies CIDR math; it may be nil, in which case address counting is skipped.
func Estimate(targets []*model.Target, pol *policy.ScanPolicy, cidrTool capability.CIDRTool) (*ExpansionEstimate, error) {
	if pol == nil {
		return nil, fmt.Errorf("nil policy")
	}
	est := &ExpansionEstimate{}
	for _, t := range targets {
		switch t.Type {
		case model.TargetCIDR:
			est.Prefixes++
			if cidrTool == nil {
				est.Targets++
				continue
			}
			n, err := cidrTool.AddressCount(t.Value)
			if err != nil {
				return nil, fmt.Errorf("count cidr %q: %w", t.Value, err)
			}
			est.Addresses += satInt64(n)
			shards, err := ShardCIDR(cidrTool, t.Value, DefaultShardSize)
			if err != nil {
				return nil, fmt.Errorf("shard cidr %q: %w", t.Value, err)
			}
			est.Targets += len(shards)
		case model.TargetIPRange:
			if cidrTool == nil {
				est.Targets++
				continue
			}
			start, end, err := rangeBounds(t.Value)
			if err != nil {
				return nil, err
			}
			cidrs, err := cidrTool.RangeToCIDRs(start, end)
			if err != nil {
				return nil, fmt.Errorf("range to cidrs %q: %w", t.Value, err)
			}
			est.Prefixes += len(cidrs)
			for _, c := range cidrs {
				n, err := cidrTool.AddressCount(c)
				if err != nil {
					return nil, fmt.Errorf("count cidr %q: %w", c, err)
				}
				est.Addresses += satInt64(n)
				shards, err := ShardCIDR(cidrTool, c, DefaultShardSize)
				if err != nil {
					return nil, fmt.Errorf("shard cidr %q: %w", c, err)
				}
				est.Targets += len(shards)
			}
		case model.TargetASN:
			// Prefixes are only known after a network resolution stage.
			est.RequiresASN = true
			est.Targets++
		default:
			est.Targets++
		}
	}

	b := pol.Target.ExpansionBudget
	if b.MaxTargets > 0 && est.Targets > b.MaxTargets {
		est.Exceeds = true
		est.Reasons = append(est.Reasons, fmt.Sprintf("targets %d exceeds max_targets %d", est.Targets, b.MaxTargets))
	}
	if b.MaxAddresses > 0 && est.Addresses > b.MaxAddresses {
		est.Exceeds = true
		est.Reasons = append(est.Reasons, fmt.Sprintf("addresses %d exceeds max_addresses %d", est.Addresses, b.MaxAddresses))
	}
	if b.MaxPrefixes > 0 && est.Prefixes > b.MaxPrefixes {
		est.Exceeds = true
		est.Reasons = append(est.Reasons, fmt.Sprintf("prefixes %d exceeds max_prefixes %d", est.Prefixes, b.MaxPrefixes))
	}
	if est.RequiresASN {
		est.Reasons = append(est.Reasons, "asn targets require resolution before they can be sized")
	}

	est.EstDuration = estimateDuration(est, pol)
	return est, nil
}

// estimateDuration makes a coarse duration estimate from the dominant rate.
func estimateDuration(est *ExpansionEstimate, pol *policy.ScanPolicy) time.Duration {
	if port, ok := pol.Execution["port_scan"]; ok && port.PPS > 0 && est.Addresses > 0 {
		secs := float64(est.Addresses) / float64(port.PPS)
		return time.Duration(secs * float64(time.Second))
	}
	if res, ok := pol.Execution["resolve"]; ok && res.QPS > 0 && est.Targets > 0 {
		secs := float64(est.Targets) / res.QPS
		return time.Duration(secs * float64(time.Second))
	}
	return 0
}

// rangeBounds splits a normalized "start-end" ip_range value.
func rangeBounds(value string) (string, string, error) {
	parts := strings.SplitN(value, "-", 2)
	if len(parts) != 2 {
		return "", "", fmt.Errorf("bad ip_range %q", value)
	}
	return strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), nil
}

// ShardCIDR splits a CIDR into shards of at most maxAddrs addresses.
func ShardCIDR(cidrTool capability.CIDRTool, cidr string, maxAddrs int) ([]string, error) {
	if maxAddrs <= 0 {
		maxAddrs = DefaultShardSize
	}
	n, err := cidrTool.AddressCount(cidr)
	if err != nil {
		return nil, err
	}
	if n <= uint64(maxAddrs) {
		return []string{cidr}, nil
	}
	parts64 := (n + uint64(maxAddrs) - 1) / uint64(maxAddrs)
	if parts64 > maxShards {
		return nil, fmt.Errorf("cidr %q too large to shard (%d parts)", cidr, parts64)
	}
	return cidrTool.Split(cidr, int(parts64))
}
