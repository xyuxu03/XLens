package capability

import "context"

// CaptureStatus is the read-only runtime surface of the embedded
// traffic-capture proxy (ADR 0012), surfaced through REST for operators.
type CaptureStatus struct {
	Enabled   bool   `json:"enabled"`
	Listen    string `json:"listen"`
	ProjectID string `json:"project_id"`
	Running   bool   `json:"running"`
	CAReady   bool   `json:"ca_ready"`
	// Captured counts records ingested into the endpoint table since boot.
	Captured int64 `json:"captured"`
	// Dropped counts out-of-scope hits discarded by the project scope.
	Dropped int64 `json:"dropped"`
}

// CapturedRequest is one MITM-observed request/response pair handed to the
// ingester by the capture adapter.
type CapturedRequest struct {
	Method      string
	URL         string
	StatusCode  int
	ContentType string
}

// CaptureIngester is the sink the capture adapter feeds observed traffic
// into (implemented by the service layer; the adapter stays transport-only).
type CaptureIngester interface {
	Ingest(ctx context.Context, r CapturedRequest)
}

// CaptureRuntime is the operator-facing runtime surface (status + CA
// download) implemented by the capture adapter and wrapped by the service
// layer. PD-free so the layering rules hold (ADR 0012 §A.9).
type CaptureRuntime interface {
	Status() CaptureStatus
	// CAPEM returns the MITM root certificate in PEM form for installation
	// into the operator's browser trust store.
	CAPEM() ([]byte, error)
}

// CaptureSession is one per-scan MITM capture window (ADR 0013): a loopback
// proxy the exec layer points engines at; observed exchanges flow to the
// collector registered when the session opened. Close releases the
// listener; collectors may fire until Close returns.
type CaptureSession interface {
	// URL is the loopback http proxy URL for engine Proxy options.
	URL() string
	Close()
}

// CaptureDriver opens capture sessions (implemented by the capture adapter;
// wired into exec.TrafficCapture in cmd). PD-free for the layering rules.
type CaptureDriver interface {
	// Session opens one capture window chained to upstream (the job's
	// guard proxy URL — per-hop scope/egress enforcement stays intact,
	// ADR 0011; empty = direct egress). collect is called from proxy
	// goroutines for every observed request/response pair (already filtered
	// to http/https schemes).
	Session(upstream string, collect func(CapturedRequest)) (CaptureSession, error)
}
