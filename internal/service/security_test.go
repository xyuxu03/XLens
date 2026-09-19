package service_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/xyuxu/xlens/internal/service"
	"github.com/xyuxu/xlens/internal/testenv"
)

func TestScopeGuardPenetration(t *testing.T) {
	svc, _, _ := testenv.New(t)
	ctx := context.Background()
	p, err := svc.CreateProject(ctx, "guard", []string{"scanme.sh"}, []string{"10.0.0.0/8"})
	require.NoError(t, err)

	cases := []struct {
		name       string
		capability string
		params     map[string]any
	}{
		{"域名后缀伪装", "subfinder", map[string]any{"domain": "scanme.sh.evil.com"}},
		{"裸后缀域", "subfinder", map[string]any{"domain": "notscanme.sh"}},
		{"大写伪装", "subfinder", map[string]any{"domain": "EVIL.SCANME.SH.ATTACK.COM"}},
		{"IP 越界", "asn", map[string]any{"ips": []string{"8.8.8.8"}}},
		{"IP 混入越界", "dnsx", map[string]any{"names": []string{"www.scanme.sh", "192.0.2.1"}}},
		{"CIDR 越界", "naabu", map[string]any{"targets": []string{"192.168.0.0/16"}}},
		{"CIDR 部分重叠", "naabu", map[string]any{"targets": []string{"10.255.0.0/16", "10.255.255.0/24", "172.16.0.0/12"}}},
		{"URL host 越界", "httpx", map[string]any{"targets": []string{"https://evil.com/"}}},
		{"host:port 越界", "tlsx", map[string]any{"hosts": []string{"evil.com:443"}}},
		{"alterx root 越界", "alterx", map[string]any{"domains": []string{"www.scanme.sh"}, "root": "evil.com"}},
		{"配方域越界", "", map[string]any{"domain": "evil.com"}},
	}
	for _, tc := range cases {
		req := service.CreateTaskRequest{ProjectID: p.ID, Params: tc.params}
		if tc.name == "配方域越界" {
			req.Recipe = "passive_recon"
		} else {
			req.Capability = tc.capability
		}
		_, err := svc.CreateTask(ctx, req)
		require.ErrorIs(t, err, service.ErrOutOfScope, tc.name)
	}

	allow := []struct {
		name       string
		capability string
		params     map[string]any
	}{
		{"域内子域", "dnsx", map[string]any{"names": []string{"www.scanme.sh"}}},
		{"scope 内 IP", "asn", map[string]any{"ips": []string{"10.1.2.3"}}},
		{"scope 内 CIDR", "naabu", map[string]any{"targets": []string{"10.1.0.0/24"}}},
		{"scope 内 URL", "httpx", map[string]any{"targets": []string{"https://www.scanme.sh/"}}},
	}
	for _, tc := range allow {
		_, err := svc.CreateTask(ctx, service.CreateTaskRequest{
			ProjectID: p.ID, Capability: tc.capability, Params: tc.params,
		})
		require.NoError(t, err, tc.name)
	}
}
