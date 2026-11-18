package ai

import (
	"context"
	"fmt"
	"strings"

	"github.com/xyuxu/xlens/internal/core/audit"
)

// Principal is the minimal authenticated identity AI needs. It deliberately
// lives outside auth so storage -> ai never imports the auth service/storage.
type Principal struct {
	UserID string
	Role   string
}

type principalContextKey struct{}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

type requestPrincipal struct {
	UserID        string
	Role          string
	Authenticated bool
}

func principalFrom(ctx context.Context) requestPrincipal {
	if principal, ok := ctx.Value(principalContextKey{}).(Principal); ok {
		userID := strings.TrimSpace(principal.UserID)
		if userID == "" {
			userID = "authenticated-user"
		}
		return requestPrincipal{UserID: userID, Role: principal.Role, Authenticated: true}
	}
	actor, _ := audit.ActorFrom(ctx)
	if actor == "system" {
		actor = "local"
	}
	return requestPrincipal{UserID: actor, Role: "admin"}
}

func (s *Service) appendChat(ctx context.Context, message *StoredChatMessage) error {
	principal := principalFrom(ctx)
	if owned, ok := s.store.(OwnedChatStore); ok {
		message.UserID = principal.UserID
		return owned.AppendOwnedChatMessage(ctx, message)
	}
	if principal.Authenticated {
		return fmt.Errorf("%w: chat store does not support user isolation", ErrDisabled)
	}
	return s.store.AppendChatMessage(ctx, message)
}

func (s *Service) listChat(ctx context.Context, projectID, conversationID string, limit int) ([]*StoredChatMessage, error) {
	principal := principalFrom(ctx)
	if owned, ok := s.store.(OwnedChatStore); ok {
		return owned.ListOwnedChatMessages(ctx, principal.UserID, projectID, conversationID, limit)
	}
	if principal.Authenticated {
		return nil, fmt.Errorf("%w: chat store does not support user isolation", ErrDisabled)
	}
	return s.store.ListChatMessages(ctx, conversationID, limit)
}

func (s *Service) clearChat(ctx context.Context, projectID, conversationID string) (int, error) {
	principal := principalFrom(ctx)
	if owned, ok := s.store.(OwnedChatStore); ok {
		return owned.ClearOwnedChatMessages(ctx, principal.UserID, projectID, conversationID)
	}
	if principal.Authenticated {
		return 0, fmt.Errorf("%w: chat store does not support user isolation", ErrDisabled)
	}
	return s.store.ClearChatMessages(ctx, conversationID)
}

func authorizeRun(ctx context.Context, run *Run) error {
	if run.Kind != ChatKind {
		return nil
	}
	principal := principalFrom(ctx)
	if run.UserID == "" {
		if principal.Authenticated {
			return fmt.Errorf("%w: legacy chat run has no owner", ErrActionConflict)
		}
		return nil
	}
	if run.UserID != principal.UserID {
		return fmt.Errorf("%w: chat run belongs to another user", ErrActionConflict)
	}
	return nil
}

func authorizeAction(ctx context.Context, action *Action) error {
	if action.UserID == "" {
		return nil // legacy Assist actions predate user-bound Chat actions.
	}
	principal := principalFrom(ctx)
	if action.UserID != principal.UserID {
		return fmt.Errorf("%w: action belongs to another user", ErrActionConflict)
	}
	return nil
}
