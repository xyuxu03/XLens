package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/realtime"
)

const (
	maxStreamRefLen     = 256
	maxLastEventIDLen   = 512
	streamRetryAfterSec = "5"
)

// scanStream serves the SSE stream for one scan.
func (r *Router) scanStream(c *gin.Context) {
	wrote := false
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("scan stream panic", "panic", rec)
			if !wrote && !c.Writer.Written() {
				c.Writer.Header().Del("Content-Type")
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			}
		}
	}()

	if r == nil || r.svc == nil || r.svc.Realtime == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "scan stream not implemented"})
		return
	}
	if !consoleStreamEnabled("scan") {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "scan stream disabled"})
		return
	}
	hub := r.svc.Realtime
	ref := strings.TrimSpace(c.Param("id"))
	if !validStreamRef(ref) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid scan id"})
		return
	}
	ctx := c.Request.Context()
	sc, stages, err := hub.ResolveScan(ctx, ref)
	if err != nil {
		streamResolveError(c, err, "scan not found")
		return
	}

	lastID := streamLastEventID(c)
	baseline := &realtime.ScanBaseline{Scan: sc, Stages: stages}
	if seq, seqErr := hub.LatestEventSeq(ctx, sc.ID); seqErr == nil {
		baseline.LatestEventSeq = seq
		baseline.SeqKnown = true
	}
	viewer := secretHidden(c)
	sub, resume, err := hub.SubscribeScan(realtime.ScanSubscribeOptions{
		SubscribeOptions: realtime.SubscribeOptions{
			Principal:   streamPrincipalKey(c),
			LastEventID: lastID,
			Viewer:      viewer,
		},
		ScanID:   sc.ID,
		Baseline: baseline,
	})
	if err != nil {
		streamSubscribeError(c, err)
		return
	}
	defer sub.Unsubscribe()

	writer := newSSEWriter(c, hub.WriteTimeout())
	scope := realtime.ScanScope(sc.ID)
	if err := writer.writeFrame(realtime.Frame{Event: "ready", Data: hub.ReadyPayload(scope)}); err != nil {
		return
	}
	wrote = true

	sawTerminal := false
	if resume.ResetReason != "" {
		if err := writer.writeFrame(realtime.Frame{
			Event: "reset", Data: realtime.EncodeResetPayload(sanitizeStreamReason(resume.ResetReason)),
		}); err != nil {
			return
		}
	} else {
		for _, f := range resume.Replay {
			if err := writer.writeFrame(f); err != nil {
				return
			}
			if f.Event == "terminal" {
				sawTerminal = true
				break
			}
		}
		if sawTerminal {
			return
		}
	}

	// Handshake (or valid-cursor resurrection) always closes with an
	// authoritative visible snapshot; it contains no policy or credentials.
	snap, snapErr := projectScanSnapshot(sc, time.Now().UTC(), viewer)
	if snapErr != nil {
		return
	}
	if err := writer.writeFrame(hub.RecordFrame(scope, "snapshot", snap)); err != nil {
		return
	}
	if sc.Status.Terminal() {
		seq := baseline.LatestEventSeq
		if err := writer.writeFrame(hub.RecordFrame(scope, "terminal",
			realtime.EncodeTerminalPayload(sc.ID, sc.Status, seq))); err != nil {
			return
		}
		return
	}

	serveStreamLoop(ctx, c, hub, sub, writer, func() bool { return r.streamRevalidate(c) })
}

// eventsStream serves the SSE scope stream for scan list/dashboard changes.
func (r *Router) eventsStream(c *gin.Context) {
	wrote := false
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("events stream panic", "panic", rec)
			if !wrote && !c.Writer.Written() {
				c.Writer.Header().Del("Content-Type")
				c.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
			}
		}
	}()

	if r == nil || r.svc == nil || r.svc.Realtime == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "events stream not implemented"})
		return
	}
	if !consoleStreamEnabled("scope") {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "events stream disabled"})
		return
	}
	hub := r.svc.Realtime
	ctx := c.Request.Context()

	scope := realtime.GlobalScope()
	if raw, present := c.GetQuery("project_id"); present {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" {
			c.JSON(http.StatusBadRequest, gin.H{"error": "project_id must not be empty"})
			return
		}
		if !validStreamRef(trimmed) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid project_id"})
			return
		}
		project, err := hub.ResolveProject(ctx, trimmed)
		if err != nil {
			streamResolveError(c, err, "project not found")
			return
		}
		scope = realtime.ProjectScope(project.ID)
	}

	baseline, err := hub.ReadScopeBaseline(ctx, scope)
	if err != nil {
		streamResolveError(c, err, "project not found")
		return
	}
	lastID := streamLastEventID(c)
	viewer := secretHidden(c)
	sub, resume, err := hub.SubscribeScope(realtime.ScopeSubscribeOptions{
		SubscribeOptions: realtime.SubscribeOptions{
			Principal:   streamPrincipalKey(c),
			LastEventID: lastID,
			Viewer:      viewer,
		},
		Scope:    scope,
		Baseline: baseline,
	})
	if err != nil {
		streamSubscribeError(c, err)
		return
	}
	defer sub.Unsubscribe()

	writer := newSSEWriter(c, hub.WriteTimeout())
	if err := writer.writeFrame(realtime.Frame{Event: "ready", Data: hub.ReadyPayload(scope)}); err != nil {
		return
	}
	wrote = true

	if resume.ResetReason != "" {
		if err := writer.writeFrame(realtime.Frame{
			Event: "reset", Data: realtime.EncodeResetPayload(sanitizeStreamReason(resume.ResetReason)),
		}); err != nil {
			return
		}
	} else {
		for _, f := range resume.Replay {
			if err := writer.writeFrame(f); err != nil {
				return
			}
			if streamEventStops(f.Event) {
				return
			}
		}
	}

	snap := projectScopeChangedData(scope, []string{"snapshot"}, nil, nil)
	if err := writer.writeFrame(hub.RecordFrame(scope, "scope_changed", snap)); err != nil {
		return
	}
	serveStreamLoop(ctx, c, hub, sub, writer, func() bool { return r.streamRevalidate(c) })
}

// ---------------------------------------------------------------------------
// SSE transport helpers
// ---------------------------------------------------------------------------

type sseWriter struct {
	w            gin.ResponseWriter
	rc           *http.ResponseController
	ctx          context.Context
	writeTimeout time.Duration
	started      bool
}

func newSSEWriter(c *gin.Context, writeTimeout time.Duration) *sseWriter {
	h := c.Writer.Header()
	h.Set("Content-Type", "text/event-stream; charset=utf-8")
	h.Set("Cache-Control", "no-cache, no-store, no-transform")
	h.Set("X-Accel-Buffering", "no")
	h.Set("Connection", "keep-alive")
	return &sseWriter{
		w:            c.Writer,
		rc:           http.NewResponseController(c.Writer),
		ctx:          c.Request.Context(),
		writeTimeout: writeTimeout,
	}
}

func validSSEID(id string) bool {
	if id == "" {
		return false
	}
	return !strings.ContainsAny(id, "\r\n\x00")
}

func (s *sseWriter) writeFrame(f realtime.Frame) error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if s.writeTimeout > 0 {
		_ = s.rc.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	}
	var buf bytes.Buffer
	if f.Event != "" {
		fmt.Fprintf(&buf, "event: %s\n", f.Event)
	}
	if validSSEID(f.ID) {
		fmt.Fprintf(&buf, "id: %s\n", f.ID)
	}
	writeSSEData(&buf, f.Data)
	buf.WriteByte('\n')
	if _, err := s.w.Write(buf.Bytes()); err != nil {
		return err
	}
	if err := s.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	s.started = true
	return nil
}

func (s *sseWriter) writeHeartbeat() error {
	if err := s.ctx.Err(); err != nil {
		return err
	}
	if s.writeTimeout > 0 {
		_ = s.rc.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	}
	if _, err := s.w.Write([]byte(": heartbeat\n\n")); err != nil {
		return err
	}
	if err := s.rc.Flush(); err != nil && !errors.Is(err, http.ErrNotSupported) {
		return err
	}
	return nil
}

func writeSSEData(buf *bytes.Buffer, data []byte) {
	if len(data) == 0 {
		data = []byte("{}")
	}
	lines := bytes.Split(data, []byte("\n"))
	for _, line := range lines {
		line = bytes.TrimSuffix(line, []byte("\r"))
		buf.WriteString("data: ")
		buf.Write(line)
		buf.WriteByte('\n')
	}
}

func streamEventStops(event string) bool {
	switch event {
	case "terminal", "removed", "access_revoked", "draining":
		return true
	}
	return false
}

func serveStreamLoop(ctx context.Context, c *gin.Context, hub *realtime.Hub, sub *realtime.Subscription, writer *sseWriter, revalidate func() bool) {
	heartbeat := hub.Heartbeat()
	if heartbeat <= 0 {
		heartbeat = 15 * time.Second
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()

	writeAndCheck := func(f realtime.Frame) (stop bool, err error) {
		if err := writer.writeFrame(f); err != nil {
			return true, err
		}
		return streamEventStops(f.Event), nil
	}

	for {
		for {
			f, ok := sub.TryNext()
			if !ok {
				break
			}
			if stop, err := writeAndCheck(f); err != nil || stop {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-sub.Notify():
		case <-sub.Closed():
			for {
				f, ok := sub.TryNext()
				if !ok {
					return
				}
				if stop, err := writeAndCheck(f); err != nil || stop {
					return
				}
			}
		case <-ticker.C:
			if revalidate != nil && !revalidate() {
				_ = writer.writeFrame(realtime.Frame{
					Event: "access_revoked",
					Data:  []byte(`{"v":1,"reason":"access_revoked"}`),
				})
				return
			}
			if err := writer.writeHeartbeat(); err != nil {
				return
			}
		}
	}
}

func (r *Router) streamRevalidate(c *gin.Context) bool {
	if r == nil || r.authSvc == nil {
		return true
	}
	header := c.GetHeader("Authorization")
	if !strings.HasPrefix(header, "Bearer ") {
		return false
	}
	token := strings.TrimSpace(strings.TrimPrefix(header, "Bearer "))
	if token == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	_, err := r.authSvc.VerifyAccessContext(ctx, token)
	return err == nil
}

func streamPrincipalKey(c *gin.Context) string {
	p := principalOf(c)
	if p == nil {
		return "local"
	}
	if p.IsAgent && p.MCPTokenID != "" {
		return "agent:" + p.MCPTokenID
	}
	if p.UserID != "" {
		return "user:" + p.UserID
	}
	if p.Username != "" {
		return "user:" + p.Username
	}
	return "local"
}

func streamLastEventID(c *gin.Context) string {
	raw := strings.TrimSpace(c.GetHeader("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(c.Query("last_event_id"))
	}
	if len(raw) > maxLastEventIDLen {
		// Treated as an invalid cursor so the connection receives a reset
		// frame instead of echoing or parsing an unbounded header.
		return "invalid-too-long"
	}
	return raw
}

func validStreamRef(ref string) bool {
	if ref == "" || len(ref) > maxStreamRefLen {
		return false
	}
	for _, r := range ref {
		if r < 0x20 || r == 0x7f || r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return false
		}
	}
	return true
}

func streamResolveError(c *gin.Context, err error, notFoundMsg string) {
	switch {
	case errors.Is(err, model.ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": notFoundMsg})
	case errors.Is(err, realtime.ErrStoreUnavailable):
		c.JSON(http.StatusNotImplemented, gin.H{"error": "stream store not configured"})
	default:
		mapError(c, err)
	}
}

func streamSubscribeError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, realtime.ErrCapacity):
		c.Header("Retry-After", streamRetryAfterSec)
		c.JSON(http.StatusTooManyRequests, gin.H{"error": "stream connection limit reached"})
	case errors.Is(err, realtime.ErrShuttingDown):
		c.Header("Retry-After", "1")
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "realtime service shutting down"})
	case errors.Is(err, realtime.ErrStoreUnavailable):
		c.JSON(http.StatusNotImplemented, gin.H{"error": "stream store not configured"})
	default:
		mapError(c, err)
	}
}

func consoleEnvBool(name string, def bool) bool {
	raw := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	if raw == "" {
		return def
	}
	switch raw {
	case "1", "true", "yes", "on", "enabled":
		return true
	case "0", "false", "no", "off", "disabled":
		return false
	default:
		return def
	}
}

func consoleStreamEnabled(kind string) bool {
	if !consoleEnvBool("XLENS_CONSOLE_REALTIME", true) {
		return false
	}
	switch kind {
	case "scan":
		return consoleEnvBool("XLENS_CONSOLE_SCAN_STREAM", true)
	case "scope":
		return consoleEnvBool("XLENS_CONSOLE_SCOPE_STREAM", true)
	}
	return true
}

func (r *Router) consoleCapabilities() gin.H {
	return gin.H{
		"stream_version":   realtime.StreamVersion,
		"event_window":     true,
		"compact_scans":    true,
		"aggregate_counts": true,
		"scan_stream":      consoleStreamEnabled("scan"),
		"scope_stream":     consoleStreamEnabled("scope"),
	}
}
