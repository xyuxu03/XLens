package reduce

import (
	"strings"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func init() {
	// page_fetch reduces one fetched watch URL to a plain URL asset
	// observation through the shared merger path (never a direct store
	// write): source=page_watch with the watch provenance — watch_id,
	// status_code, body_hash, similarity, change_kind, changed. The raw
	// body never rides the finding; it is content-addressed under
	// BodyHash in the shared blob store by the pagewatch record step.
	Register("page_fetch", func(a any) []asset.Finding { return PageFetch(a.(capability.PageWatchResult)) })
}

// PageFetch reduces one page-fetch observation to a URL finding. Missing
// watch (manual pipeline run, watch deleted mid-scan) still yields the URL
// observation — with no watch provenance.
func PageFetch(r capability.PageWatchResult) []asset.Finding {
	u := strings.TrimSpace(r.URL)
	if u == "" {
		u = strings.TrimSpace(r.WatchedURL)
	}
	if u == "" {
		return nil
	}
	attrs := map[string]any{
		"source":      "page_watch",
		"status_code": r.StatusCode,
		"length":      r.Length,
	}
	if r.WatchedURL != "" && r.WatchedURL != u {
		attrs["watched_url"] = r.WatchedURL
	}
	if r.WatchID != "" {
		attrs["watch_id"] = r.WatchID
	}
	if r.BodyHash != "" {
		attrs["body_hash"] = r.BodyHash
	}
	if r.ContentType != "" {
		attrs["content_type"] = r.ContentType
	}
	if r.ChangeKind != "" {
		attrs["change_kind"] = r.ChangeKind
		attrs["changed"] = r.Changed
	}
	if r.Similarity > 0 {
		attrs["similarity"] = r.Similarity
	}
	if !r.Recorded {
		// The observation landed even though the watch history did not
		// (e.g. the watch was deleted while the scan was queued) — say so
		// instead of pretending a watch row exists.
		attrs["watch_recorded"] = false
	}
	f := asset.Finding{
		Type:   asset.TypeURL,
		Value:  u,
		Attrs:  attrs,
		Source: "page_watch",
	}
	// Mirror the crawl/url-history reducer's web-app membership edge so
	// watched URLs join the same asset graph.
	if origin, err := asset.NormalizeOrigin(u); err == nil {
		f.Relations = append(f.Relations, asset.FindingRelation{
			Relation: asset.RelBelongsTo,
			Target:   asset.Ref{Type: asset.TypeWebApp, Value: origin},
		})
	}
	return []asset.Finding{f}
}
