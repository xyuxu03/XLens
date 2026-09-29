package service

import (
	"github.com/xyuxu/xlens/internal/capability"
)

// CaptureService is the service-layer window onto the embedded traffic
// capture proxy (ADR 0012). Nil-safe: without capture enabled the REST
// surface reports disabled instead of erroring.
type CaptureService struct {
	rt capability.CaptureRuntime
}

// NewCaptureService wraps the adapter runtime (nil = feature off).
func NewCaptureService(rt capability.CaptureRuntime) *CaptureService {
	return &CaptureService{rt: rt}
}

// Status reports the capture proxy state (disabled when off).
func (s *CaptureService) Status() capability.CaptureStatus {
	if s == nil || s.rt == nil {
		return capability.CaptureStatus{}
	}
	return s.rt.Status()
}

// CAPEM returns the MITM root certificate (nil-safe).
func (s *CaptureService) CAPEM() ([]byte, error) {
	if s == nil || s.rt == nil {
		return nil, errValidation("traffic capture is not enabled")
	}
	return s.rt.CAPEM()
}
