package reduce

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/capability"
	"github.com/xyuxu/xlens/internal/core/asset"
)

func TestBruteReducer(t *testing.T) {
	findings := Brute(capability.BruteResult{
		Host: "10.0.0.5", Port: 22, Service: "ssh",
		Username: "root", Password: "hunter2", Banner: "SSH-2.0-OpenSSH_8.9",
	})
	require.Len(t, findings, 1)
	f := findings[0]
	require.Equal(t, asset.TypeSecret, f.Type, "weak-password hits are credential findings (the sensitive-scan type)")
	require.Equal(t, "hunter2", f.Value, "the raw password rides the VALUE (masked by the viewer policy), never attrs")
	require.Equal(t, "brute", f.Source)
	require.Equal(t, "weak_password", f.Attrs["kind"])
	require.Equal(t, "root", f.Attrs["username"])
	require.Equal(t, "10.0.0.5", f.Attrs["host"])
	require.Equal(t, 22, f.Attrs["port"])
	require.Equal(t, "ssh", f.Attrs["service"])
	require.Equal(t, "SSH-2.0-OpenSSH_8.9", f.Attrs["banner"])
	// Reversed has_vuln edge on the attacked host (vuln reducer convention).
	require.Len(t, f.Relations, 1)
	rel := f.Relations[0]
	require.Equal(t, asset.RelHasVuln, rel.Relation)
	require.True(t, rel.Reversed)
	require.Equal(t, asset.TypeIP, rel.Target.Type)
	require.Equal(t, "10.0.0.5", rel.Target.Value)
}

func TestBruteReducerHostnameTargetRef(t *testing.T) {
	findings := Brute(capability.BruteResult{Host: "db.example.com", Port: 5432, Service: "postgresql", Username: "u", Password: "p"})
	rel := findings[0].Relations[0]
	require.Equal(t, asset.TypeSubdomain, rel.Target.Type)
}

func TestBruteReducerDropsIncomplete(t *testing.T) {
	for _, r := range []capability.BruteResult{
		{},
		{Host: "h", Port: 0, Username: "u", Password: "p"},
		{Host: "", Port: 22, Username: "u", Password: "p"},
		{Host: "h", Port: 22, Username: "", Password: "p"},
		{Host: "h", Port: 22, Username: "u", Password: ""},
	} {
		require.Nil(t, Brute(r), "incomplete result %#v must not emit a finding", r)
	}
}
