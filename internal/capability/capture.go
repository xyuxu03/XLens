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
