package mcp

import (
	"context"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/service"
)

// registerOOBTools registers out-of-band interaction sessions (interactsh):
// the way agents prove SSRF/RCE/blind-XSS by watching callbacks.
func registerOOBTools(s *mcp.Server, svc *service.Services) {
	type noneIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "oob_new_session", Description: "Start an out-of-band interaction session (interactsh) and get its callback URL. Use it to prove blind findings (SSRF, RCE, blind XSS/SQLi): point the vulnerable parameter at this URL, then poll oob_get_interactions. Requires oob.enabled."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			id, url, err := svc.OOB.NewSession(ctx)
			if err != nil {
				return nil, nil, err
			}
			return toolOut(map[string]string{"session_id": id, "url": url}, nil)
		})

	type oobInteractionsIn struct {
		SessionID string `json:"session_id"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "oob_get_interactions", Description: "Get the interactions observed by an OOB session so far (DNS/HTTP callbacks with raw requests). A hit here is proof the target reached out."},
		func(ctx context.Context, req *mcp.CallToolRequest, in oobInteractionsIn) (*mcp.CallToolResult, any, error) {
			ix, err := svc.OOB.Interactions(in.SessionID)
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(listOut("interactions", ix), nil)
		})
}
