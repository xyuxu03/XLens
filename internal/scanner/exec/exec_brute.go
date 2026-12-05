package exec

import (
	"context"
	"encoding/json"
	"net"
	"strconv"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
)

// Brute builds an Executor for the brute capability: fingerprinted services
// (model.BruteTarget records via service_records_to_brute_targets) are
// brute-forced with the platform weak-password dictionary. Terminal
// capability — no stage output records (toRecords returns nil).
//
// Three gates keep the stage inert unless everything lines up:
//  1. the pipeline template marks the stage Optional, so an unwired executor
//     auto-skips at materialization;
//  2. the per-scan policy must opt in (capability.bruteforce.enabled=true —
//     default false, credential brute-forcing never runs by accident);
//  3. the adapter must report a non-empty weak-password dictionary
//     (Configured), otherwise the stage skips naturally like the other
//     dictionary-driven stages.
func Brute(b capability.CredentialBruter, base capability.BruteQuery) *Executor {
	e := &Executor{capability: "brute"}
	e.run = func(ctx context.Context, job *model.Job, records []json.RawMessage, emit model.EmitFunc) error {
		targets, err := decode[model.BruteTarget](records)
		if err != nil {
			return err
		}
		jp, err := policyOf(job)
		if err != nil {
			return err
		}
		// The bruteforce option subtree is validated (unknown keys rejected)
		// and its Enabled flag gates the stage per scan.
		o, oerr := capOpts[policy.BruteforceOptions](jp)
		if oerr != nil {
			return oerr
		}
		if !o.Enabled {
			return nil
		}
		if b == nil {
			return nil
		}
		if !b.Configured() {
			return nil
		}
		g := guardOf(jp.Enforcement)
		hosts := make([]string, 0, len(targets))
		q := base
		q.Targets = q.Targets[:0]
		for _, t := range targets {
			if t.Host == "" || t.Port <= 0 || t.Service == "" {
				continue
			}
			if !g.hostAllowed(net.JoinHostPort(t.Host, strconv.Itoa(t.Port))) {
				continue
			}
			q.Targets = append(q.Targets, capability.BruteTarget{Host: t.Host, Port: t.Port, Service: t.Service})
			hosts = append(hosts, t.Host)
		}
		if len(q.Targets) == 0 {
			return nil
		}
		if err := e.throttle(ctx, job, hosts); err != nil {
			return err
		}
		em, err := e.sink(ctx, job, "brute", 0, emit)
		if err != nil {
			return err
		}
		applyBruteExecution(&q, jp.ExecutionPolicy)
		q.Proxy = jp.ProxyURL
		return b.Brute(ContextWithGuard(ctx, jp.Enforcement, jp.ProxyURL), q, func(res capability.BruteResult) error { return em(res) })
	}
	return e
}
