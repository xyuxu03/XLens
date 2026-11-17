package ai

import (
	"context"
	"fmt"
	"strings"
)

type runRecoveryStore interface {
	RecoverRuns(context.Context) error
}

func (s *Service) registerRun(parent context.Context, runID string) (context.Context, func()) {
	ctx, cancel := context.WithCancel(parent)
	s.runMu.Lock()
	if s.runWorkers == nil {
		s.runWorkers = make(map[string]context.CancelFunc)
	}
	s.runWorkers[runID] = cancel
	s.runMu.Unlock()
	var once bool
	unregister := func() {
		if once {
			return
		}
		once = true
		cancel()
		s.runMu.Lock()
		delete(s.runWorkers, runID)
		s.runMu.Unlock()
	}
	return ctx, unregister
}

func (s *Service) cancelActiveRun(runID string) {
	s.runMu.Lock()
	cancel := s.runWorkers[runID]
	s.runMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// ensureRunActive closes the small race between Run insertion and worker
// registration, and prevents cancelled runs from publishing late results.
func (s *Service) ensureRunActive(ctx context.Context, run *Run) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	latest, err := s.store.GetRun(ctx, run.ID)
	if err != nil {
		return err
	}
	switch latest.Status {
	case RunCancelled:
		return context.Canceled
	case RunCompleted, RunFailed, RunInterrupted:
		return fmt.Errorf("ai run already reached terminal state %s", latest.Status)
	default:
		return nil
	}
}

func estimateTokens(parts ...string) int {
	total := 0
	for _, part := range parts {
		// Byte-based estimation is deliberately conservative for ASCII-heavy
		// JSON and bounded for UTF-8; provider usage overrides it when present.
		total += len([]byte(part))
	}
	if total == 0 {
		return 0
	}
	return (total + 3) / 4
}

func accountCompletion(run *Run, request CompletionRequest, result CompletionResult, estimated *bool) {
	if result.InputTokens <= 0 {
		result.InputTokens = estimateTokens(request.System, request.Input)
		*estimated = true
	}
	if result.OutputTokens <= 0 {
		result.OutputTokens = estimateTokens(result.Content)
		*estimated = true
	}
	run.InputTokens += result.InputTokens
	run.OutputTokens += result.OutputTokens
}

func markEstimatedUsage(run *Run, estimated bool) {
	if estimated {
		run.TokenUsageSource = "estimated"
	} else if strings.TrimSpace(run.TokenUsageSource) == "" {
		run.TokenUsageSource = "provider"
	}
}
