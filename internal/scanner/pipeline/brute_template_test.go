package pipeline

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/scanner/model"
)

// TestWeakPasswordTemplateIsValid pins the focused weak-password pipeline:
// port discovery → service fingerprinting → optional credential brute.
func TestWeakPasswordTemplateIsValid(t *testing.T) {
	tmpl, ok := TemplateByName("weak_password")
	require.True(t, ok)
	require.NoError(t, ValidateTemplate(tmpl))
	require.Len(t, tmpl.Stages, 3)
	require.Equal(t, CapBrute, tmpl.Stages[2].Capability)
	require.True(t, tmpl.Stages[2].Optional, "brute is opt-in: the scheduler auto-skips it without an executor")
	require.Equal(t, "service_records_to_brute_targets", tmpl.Stages[2].Inputs[0].Convert)
}

// TestServiceScanCarriesBruteStage pins the service_scan extension: brute
// consumes the fingerprint stage's service records.
func TestServiceScanCarriesBruteStage(t *testing.T) {
	tmpl, ok := TemplateByName("service_scan")
	require.True(t, ok)
	require.NoError(t, ValidateTemplate(tmpl))
	var brute *StageTemplate
	for i := range tmpl.Stages {
		if tmpl.Stages[i].Name == "brute" {
			brute = &tmpl.Stages[i]
		}
	}
	require.NotNil(t, brute, "service_scan must carry the optional brute stage")
	require.True(t, brute.Optional)
	require.Equal(t, []InputEdge{{From: "fingerprint", Convert: "service_records_to_brute_targets"}}, brute.Inputs)
}

func TestServiceRecordsToBruteTargets(t *testing.T) {
	in := []json.RawMessage{
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 22, Protocol: "ssh"}),
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 5432, Protocol: "postgresql"}),
		// fingerprintx reports HTTP/2 without a scheme: TLS decides.
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 443, Protocol: "http2", TLS: true}),
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 8080, Protocol: "http2"}),
		// duplicate (overlapping stage batches) is dropped.
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 22, Protocol: "ssh"}),
		// incomplete records are dropped.
		encode(t, model.ServiceRecord{IP: "", Port: 22, Protocol: "ssh"}),
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 0, Protocol: "ssh"}),
		encode(t, model.ServiceRecord{IP: "1.2.3.4", Port: 25, Protocol: ""}),
	}
	got := runConverter[model.BruteTarget](t, "service_records_to_brute_targets", in)
	require.Equal(t, []model.BruteTarget{
		{Host: "1.2.3.4", Port: 22, Service: "ssh"},
		{Host: "1.2.3.4", Port: 5432, Service: "postgresql"},
		{Host: "1.2.3.4", Port: 443, Service: "https"},
		{Host: "1.2.3.4", Port: 8080, Service: "http"},
	}, got)
}

func TestBruteCapabilityRegistered(t *testing.T) {
	info, ok := Capability(CapBrute)
	require.True(t, ok)
	require.Equal(t, 1, info.Phase)
	require.Equal(t, InputBruteTargets, info.Contract.Input)
	require.Equal(t, InputKind(""), info.Contract.Output, "brute is a terminal consumer")
}

// The fingerprint capability must produce stage records for the brute stage
// to consume (it was terminal before the brute capability existed).
func TestServiceFingerprintProducesServiceRecords(t *testing.T) {
	info, ok := Capability(CapServiceFP)
	require.True(t, ok)
	require.Equal(t, InputServiceRecords, info.Contract.Output)
}
