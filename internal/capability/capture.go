package capability

// CapturedRequest is one MITM-observed request/response pair handed to the
// collector by the capture adapter (per-scan capture window, ADR 0013).
type CapturedRequest struct {
	Method      string
	URL         string
	StatusCode  int
	ContentType string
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
