package mcp

import (
	"context"
	"errors"

	mcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/xyuxu/xlens/internal/notify"
	"github.com/xyuxu/xlens/internal/service"
)

// registerNotifyTools registers the notification-channel tools (M11): agents
// can subscribe webhooks/IM robots to scan-finished/new-asset/vuln events.
func registerNotifyTools(s *mcp.Server, svc *service.Services) {
	need := func() (*service.NotificationService, error) {
		if svc.Notifications == nil {
			return nil, errors.New("notification store not configured")
		}
		return svc.Notifications, nil
	}

	type noneIn struct{}
	mcp.AddTool(s, &mcp.Tool{Name: "list_notify_events", Description: "List the subscribable notification event types and channel kinds."},
		func(ctx context.Context, req *mcp.CallToolRequest, _ noneIn) (*mcp.CallToolResult, any, error) {
			return toolOut(map[string]any{"events": service.EventCatalog(), "kinds": notify.Kinds()}, nil)
		})

	type listChannelsIn struct {
		ProjectID string `json:"project_id,omitempty"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "list_notification_channels", Description: "List notification channels (secrets masked)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in listChannelsIn) (*mcp.CallToolResult, any, error) {
			ns, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			lst, err := ns.List(ctx, in.ProjectID)
			return toolOut(listOut("channels", lst), err)
		})

	type channelRefIn struct {
		Ref string `json:"ref" jsonschema:"channel id (ntf_<uuid>) or public seq"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "get_notification_channel", Description: "Get a notification channel by id/seq (secrets masked)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in channelRefIn) (*mcp.CallToolResult, any, error) {
			ns, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ns.Get(ctx, in.Ref))
		})

	type createChannelIn struct {
		Name      string         `json:"name"`
		Kind      string         `json:"kind" jsonschema:"webhook|feishu|dingtalk|wecom|serverchan|telegram"`
		Config    map[string]any `json:"config" jsonschema:"kind-specific: webhook {url,secret?}; feishu/dingtalk/wecom {webhook_url,secret?}; serverchan {key}; telegram {bot_token,chat_id}"`
		Events    []string       `json:"events" jsonschema:"scan_completed|scan_failed|new_assets|vuln_found"`
		Enabled   *bool          `json:"enabled,omitempty"`
		ProjectID string         `json:"project_id,omitempty" jsonschema:"empty = all projects"`
	}
	mcp.AddTool(s, &mcp.Tool{Name: "create_notification_channel", Description: "Create a notification channel."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createChannelIn) (*mcp.CallToolResult, any, error) {
			ns, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ns.Create(ctx, service.NotificationChannelRequest{
				Name: in.Name, Kind: in.Kind, Config: in.Config, Events: in.Events, Enabled: in.Enabled, ProjectID: in.ProjectID,
			}))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "update_notification_channel", Description: "Replace a notification channel (masked secrets can be sent back unchanged)."},
		func(ctx context.Context, req *mcp.CallToolRequest, in createChannelIn2) (*mcp.CallToolResult, any, error) {
			ns, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			return toolOut(ns.Update(ctx, in.Ref, service.NotificationChannelRequest{
				Name: in.Name, Kind: in.Kind, Config: in.Config, Events: in.Events, Enabled: in.Enabled, ProjectID: in.ProjectID,
			}))
		})

	mcp.AddTool(s, &mcp.Tool{Name: "delete_notification_channel", Description: "Delete a notification channel."},
		func(ctx context.Context, req *mcp.CallToolRequest, in channelRefIn) (*mcp.CallToolResult, any, error) {
			ns, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			if err := ns.Delete(ctx, in.Ref); err != nil {
				return toolOut(nil, err)
			}
			return toolOut(map[string]any{"deleted": true}, nil)
		})

	mcp.AddTool(s, &mcp.Tool{Name: "test_notification_channel", Description: "Send a test message through a channel."},
		func(ctx context.Context, req *mcp.CallToolRequest, in channelRefIn) (*mcp.CallToolResult, any, error) {
			ns, err := need()
			if err != nil {
				return toolOut(nil, err)
			}
			if err := ns.Test(ctx, in.Ref); err != nil {
				return toolOut(nil, err)
			}
			return toolOut(map[string]any{"sent": true}, nil)
		})
}

type createChannelIn2 struct {
	Ref       string         `json:"ref"`
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Config    map[string]any `json:"config"`
	Events    []string       `json:"events"`
	Enabled   *bool          `json:"enabled,omitempty"`
	ProjectID string         `json:"project_id,omitempty"`
}
