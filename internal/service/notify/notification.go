package notify

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/xyuxu/xlens/internal/core/asset"
	"github.com/xyuxu/xlens/internal/core/audit"
	"github.com/xyuxu/xlens/internal/enrich/monitor"
	"github.com/xyuxu/xlens/internal/netx"
	"github.com/xyuxu/xlens/internal/notify"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/platform"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// NotificationService manages outbound notification channels and the delivery
// worker (M11): scan completion / failure / new-asset / vulnerability events
// are pushed to the subscribed channels.
type notificationDeliveryStore interface {
	NotificationDelivered(ctx context.Context, eventSeq int64, channelID, eventType string) (bool, error)
	MarkNotificationDelivered(ctx context.Context, eventSeq int64, channelID, eventType string) error
}

type notificationDelivery struct {
	seq   int64
	store notificationDeliveryStore
}

type NotificationService struct {
	store      model.NotifyStore
	events     model.EventStore
	scans      *scan.ScanService
	http       *http.Client
	consoleURL string
	outbound   netx.Rules
	// audit records channel CRUD (批次 5); nil-safe.
	audit *platform.AuditService
	log   *slog.Logger
	now   func() time.Time
}

// NewNotificationService builds the notification service.
func NewNotificationService(store model.NotifyStore, events model.EventStore, scans *scan.ScanService, consoleURL string, log *slog.Logger) *NotificationService {
	if log == nil {
		log = slog.Default()
	}
	return &NotificationService{
		store:      store,
		events:     events,
		scans:      scans,
		http:       &http.Client{Timeout: 15 * time.Second},
		consoleURL: strings.TrimRight(consoleURL, "/"),
		outbound:   netx.PublicOnlyRules(),
		log:        log,
		now:        time.Now,
	}
}

// SetHTTPClient overrides the delivery client (tests).
func (s *NotificationService) SetHTTPClient(hc *http.Client) *NotificationService {
	if hc != nil {
		s.http = hc
	}
	return s
}

// SetOutboundRules explicitly overrides the public-only destination policy,
// for example for a controlled internal notification gateway. DNS answers and
// redirects are still validated by netx; tests use the same production path.
func (s *NotificationService) SetOutboundRules(rules netx.Rules) *NotificationService {
	s.outbound = rules
	return s
}

// WithAudit wires the audit recorder for channel CRUD (批次 5).
func (s *NotificationService) WithAudit(a *platform.AuditService) *NotificationService {
	s.audit = a
	return s
}

// NotificationChannelRequest is the create/update payload.
type NotificationChannelRequest struct {
	Name      string         `json:"name"`
	Kind      string         `json:"kind"`
	Config    map[string]any `json:"config"`
	Events    []string       `json:"events"`
	Enabled   *bool          `json:"enabled,omitempty"`
	ProjectID string         `json:"project_id,omitempty"`
}

// eventCatalog lists the subscribable event types.
var eventCatalog = []string{"scan_completed", "scan_failed", "new_assets", "vuln_found", "intel_new", "page_changed"}

// secretKeys are masked on read (never returned to the client).
var secretKeys = map[string]bool{"secret": true, "bot_token": true, "key": true, "token": true}

func (s *NotificationService) mask(ch *model.NotificationChannel) *model.NotificationChannel {
	out := *ch
	out.Config = map[string]any{}
	for k, v := range ch.Config {
		if secretKeys[k] {
			if str, _ := v.(string); str != "" {
				out.Config[k] = "******"
			}
			continue
		}
		if str, ok := v.(string); ok && (k == "url" || k == "webhook_url") {
			out.Config[k] = maskNotificationURL(str)
			continue
		}
		out.Config[k] = v
	}
	return &out
}

// Notification endpoints often carry reusable robot tokens in their path or
// query. Keep only the origin in read DTOs; the complete URL is write-only.
func maskNotificationURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "******"
	}
	u.User = nil
	u.Path = ""
	u.RawPath = ""
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	return u.String()
}

// Create validates and persists a channel.
func (s *NotificationService) Create(ctx context.Context, req NotificationChannelRequest) (*model.NotificationChannel, error) {
	ch, err := s.normalize(req)
	if err != nil {
		return nil, err
	}
	now := s.now()
	ch.ID = "ntf_" + uuid.NewString()
	ch.CreatedAt = now
	ch.UpdatedAt = now
	if err := s.store.CreateChannel(ctx, ch); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionChannelCreated, "channel", ch.ID, ch.Kind+" "+ch.Name)
	return s.mask(ch), nil
}

// Update replaces a channel.
func (s *NotificationService) Update(ctx context.Context, ref string, req NotificationChannelRequest) (*model.NotificationChannel, error) {
	cur, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	next, err := s.normalize(req)
	if err != nil {
		return nil, err
	}
	// Masked credentials and origin-only URLs round-trip without replacing the
	// stored secret/full endpoint.
	for k, v := range next.Config {
		str, ok := v.(string)
		if !ok {
			continue
		}
		old, exists := cur.Config[k]
		if !exists {
			continue
		}
		oldString, _ := old.(string)
		maskedURL := (k == "url" || k == "webhook_url") && str == maskNotificationURL(oldString)
		if strings.Contains(str, "******") || maskedURL {
			next.Config[k] = old
		}
	}
	next.ID = cur.ID
	next.Seq = cur.Seq
	next.CreatedAt = cur.CreatedAt
	next.UpdatedAt = s.now()
	if err := s.store.UpdateChannel(ctx, next); err != nil {
		return nil, err
	}
	s.audit.Record(ctx, audit.ActionChannelUpdated, "channel", next.ID, next.Kind+" "+next.Name)
	return s.mask(next), nil
}

// Get returns a channel by id/seq (secrets masked).
func (s *NotificationService) Get(ctx context.Context, ref string) (*model.NotificationChannel, error) {
	ch, err := s.Resolve(ctx, ref)
	if err != nil {
		return nil, err
	}
	return s.mask(ch), nil
}

// List returns channels (project-filtered), secrets masked.
func (s *NotificationService) List(ctx context.Context, projectID string) ([]*model.NotificationChannel, error) {
	list, err := s.store.ListChannels(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]*model.NotificationChannel, 0, len(list))
	for _, ch := range list {
		out = append(out, s.mask(ch))
	}
	return out, nil
}

// Delete removes a channel.
func (s *NotificationService) Delete(ctx context.Context, ref string) error {
	ch, err := s.Resolve(ctx, ref)
	if err != nil {
		return err
	}
	if err := s.store.DeleteChannel(ctx, ch.ID); err != nil {
		return err
	}
	s.audit.Record(ctx, audit.ActionChannelDeleted, "channel", ch.ID, ch.Kind+" "+ch.Name)
	return nil
}

// Test sends a test message through a channel.
func (s *NotificationService) Test(ctx context.Context, ref string) error {
	ch, err := s.Resolve(ctx, ref)
	if err != nil {
		return err
	}
	msg := notify.Message{
		Event: "test",
		Title: "XLens 通知测试",
		Lines: []string{"如果你收到这条消息，说明该通知渠道配置正确。"},
	}
	return notify.SendWithRules(ctx, s.http, ch.Kind, ch.Config, msg, s.outbound)
}

// Resolve finds a channel by id or public seq.
func (s *NotificationService) Resolve(ctx context.Context, ref string) (*model.NotificationChannel, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, contract.Invalid("channel reference is empty")
	}
	if strings.HasPrefix(ref, "ntf_") {
		ch, err := s.store.GetChannel(ctx, ref)
		if err != nil {
			return nil, contract.NotFound("notification channel not found")
		}
		return ch, nil
	}
	if n, err := atoi(ref); err == nil {
		ch, err := s.store.GetChannelBySeq(ctx, n)
		if err != nil {
			return nil, contract.NotFound("notification channel not found")
		}
		return ch, nil
	}
	return nil, contract.Invalid("channel must be an id or seq")
}

// Run is the delivery worker: it polls the global event feed for scan
// completion/failure and dispatches notifications, advancing a persisted
// cursor (restart-safe).
func (s *NotificationService) Run(ctx context.Context) {
	defer func() {
		if r := recover(); r != nil {
			s.log.Error("notification worker panic", "panic", r)
		}
	}()
	t := time.NewTicker(15 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.drain(ctx)
		}
	}
}

// DrainOnce processes the currently available event page synchronously. It is
// useful for operational checks and deterministic delivery recovery tests.
func (s *NotificationService) DrainOnce(ctx context.Context) { s.drain(ctx) }

func (s *NotificationService) drain(ctx context.Context) {
	cursor, err := s.store.GetNotifyCursor(ctx)
	if err != nil {
		s.log.Warn("notify cursor read failed", "err", err)
		return
	}
	events, err := s.events.ListEventsSince(ctx, cursor, 500)
	if err != nil {
		s.log.Warn("notify event feed failed", "err", err)
		return
	}
	completedThrough := cursor
	for _, ev := range events {
		switch ev.Type {
		case "scan_completed", "scan_failed":
			var deliveryStore notificationDeliveryStore
			if ds, ok := s.store.(notificationDeliveryStore); ok {
				deliveryStore = ds
			}
			if err := s.notifyScan(ctx, ev.ScanID, ev.Type, &notificationDelivery{seq: ev.Seq, store: deliveryStore}); err != nil {
				s.log.Warn("notification event incomplete; cursor retained for retry", "event_seq", ev.Seq, "scan", ev.ScanID, "err", err)
				if completedThrough != cursor {
					_ = s.store.SetNotifyCursor(ctx, completedThrough)
				}
				return
			}
		case "page_changed":
			var deliveryStore notificationDeliveryStore
			if ds, ok := s.store.(notificationDeliveryStore); ok {
				deliveryStore = ds
			}
			if err := s.notifyPageChanged(ctx, ev, &notificationDelivery{seq: ev.Seq, store: deliveryStore}); err != nil {
				s.log.Warn("page_changed event incomplete; cursor retained for retry", "event_seq", ev.Seq, "scan", ev.ScanID, "err", err)
				if completedThrough != cursor {
					_ = s.store.SetNotifyCursor(ctx, completedThrough)
				}
				return
			}
		}
		completedThrough = ev.Seq
	}
	if completedThrough != cursor {
		if err := s.store.SetNotifyCursor(ctx, completedThrough); err != nil {
			s.log.Warn("notify cursor write failed", "err", err)
		}
	}
}

func (s *NotificationService) notifyScan(ctx context.Context, scanID, eventType string, delivery *notificationDelivery) error {
	channels, err := s.store.ListEnabledChannels(ctx)
	if err != nil {
		return err
	}
	if len(channels) == 0 {
		return nil
	}
	detail, err := s.scans.Get(ctx, scanID)
	if err != nil {
		return err
	}
	diff, _ := s.scans.Diff(ctx, scanID)

	completion := notify.Message{
		Event: eventType,
		Title: fmt.Sprintf("XLens 扫描%s：%s", map[string]string{"scan_completed": "完成", "scan_failed": "失败"}[eventType], detail.Pipeline),
	}
	completion.Lines = append(completion.Lines, fmt.Sprintf("状态：%s", detail.Status))
	if detail.Error != "" {
		completion.Lines = append(completion.Lines, "错误："+detail.Error)
	}
	completion.Lines = append(completion.Lines, fmt.Sprintf("发现：%d", detail.Progress.Findings))
	if diff != nil && diff.Total > 0 {
		completion.Lines = append(completion.Lines, fmt.Sprintf("新增资产：%d", diff.Total))
	}
	completion.URL = s.scanURL(detail.ID, detail.Seq)

	var newAssetMsg *notify.Message
	if diff != nil && diff.Total > 0 {
		m := notify.Message{
			Event: "new_assets",
			Title: fmt.Sprintf("XLens 发现新资产：%s", detail.Pipeline),
			Lines: []string{fmt.Sprintf("本次扫描首次发现 %d 项资产", diff.Total)},
		}
		for typ, n := range diff.ByType {
			m.Lines = append(m.Lines, fmt.Sprintf("%s：%d", typ, n))
		}
		for i, v := range diff.AssetValues() {
			if i >= 10 {
				break
			}
			// Never ship secret material to external IM channels.
			if strings.HasPrefix(v, "secret ") {
				v = "secret " + asset.MaskSecretValue(strings.TrimPrefix(v, "secret "))
			}
			m.Lines = append(m.Lines, "· "+v)
		}
		m.URL = s.scanURL(detail.ID, detail.Seq)
		newAssetMsg = &m
	}

	var vulnMsg *notify.Message
	if diff != nil && diff.ByType["vulnerability"] > 0 {
		vulnMsg = &notify.Message{
			Event: "vuln_found",
			Title: fmt.Sprintf("XLens 发现漏洞：%s", detail.Pipeline),
			Lines: []string{fmt.Sprintf("命中 %d 个漏洞模板", diff.ByType["vulnerability"])},
			URL:   s.scanURL(detail.ID, detail.Seq),
		}
	}

	var failures []error
	for _, ch := range channels {
		if ch.ProjectID != "" && ch.ProjectID != detail.ProjectID {
			continue
		}
		for _, evType := range ch.Events {
			var msg *notify.Message
			switch evType {
			case eventType:
				msg = &completion
			case "new_assets":
				msg = newAssetMsg
			case "vuln_found":
				msg = vulnMsg
			}
			if msg == nil {
				continue
			}
			if delivery != nil && delivery.store != nil {
				delivered, err := delivery.store.NotificationDelivered(ctx, delivery.seq, ch.ID, evType)
				if err != nil {
					failures = append(failures, err)
					continue
				}
				if delivered {
					continue
				}
			}
			if err := notify.SendWithRules(ctx, s.http, ch.Kind, ch.Config, *msg, s.outbound); err != nil {
				s.log.Warn("notification delivery failed", "channel", ch.ID, "kind", ch.Kind, "event", evType, "err", err)
				failures = append(failures, fmt.Errorf("channel %s event %s: %w", ch.ID, evType, err))
				continue
			}
			s.log.Debug("notification delivered", "channel", ch.ID, "event", evType)
			if delivery != nil && delivery.store != nil {
				if err := delivery.store.MarkNotificationDelivered(ctx, delivery.seq, ch.ID, evType); err != nil {
					failures = append(failures, fmt.Errorf("ack channel %s event %s: %w", ch.ID, evType, err))
				}
			}
		}
	}
	return errors.Join(failures...)
}

// notifyPageChanged dispatches one page_changed event to channels subscribed to
// that event. The message carries watch/url/status/similarity/change_kind
// metadata only — never the fetched body or any secret material. Channel
// project scoping resolves through the event's scan; an absent scan leaves the
// project empty so only global channels fire.
func (s *NotificationService) notifyPageChanged(ctx context.Context, ev *model.ScanEvent, delivery *notificationDelivery) error {
	if ev == nil {
		return nil
	}
	channels, err := s.store.ListEnabledChannels(ctx)
	if err != nil {
		return err
	}
	if len(channels) == 0 {
		return nil
	}
	projectID := ""
	if s.scans != nil && strings.TrimSpace(ev.ScanID) != "" {
		if detail, derr := s.scans.Get(ctx, ev.ScanID); derr == nil && detail != nil && detail.Scan != nil {
			projectID = detail.Scan.ProjectID
		}
	}
	msg := pageChangedMessage(ev.Payload, s.consoleURL)
	var failures []error
	for _, ch := range channels {
		if ch.ProjectID != "" && ch.ProjectID != projectID {
			continue
		}
		if !containsStr(ch.Events, "page_changed") {
			continue
		}
		if delivery != nil && delivery.store != nil {
			delivered, derr := delivery.store.NotificationDelivered(ctx, delivery.seq, ch.ID, "page_changed")
			if derr != nil {
				failures = append(failures, derr)
				continue
			}
			if delivered {
				continue
			}
		}
		if err := notify.SendWithRules(ctx, s.http, ch.Kind, ch.Config, *msg, s.outbound); err != nil {
			s.log.Warn("page_changed notification delivery failed", "channel", ch.ID, "kind", ch.Kind, "err", err)
			failures = append(failures, fmt.Errorf("channel %s event page_changed: %w", ch.ID, err))
			continue
		}
		s.log.Debug("page_changed notification delivered", "channel", ch.ID, "event_seq", ev.Seq)
		if delivery != nil && delivery.store != nil {
			if err := delivery.store.MarkNotificationDelivered(ctx, delivery.seq, ch.ID, "page_changed"); err != nil {
				failures = append(failures, fmt.Errorf("ack channel %s event page_changed: %w", ch.ID, err))
			}
		}
	}
	return errors.Join(failures...)
}

// pageChangedMessage renders one page_changed event. The payload is metadata
// only (the repository never persists bodies into the event); this renderer
// copies a fixed whitelist and never passes through unknown keys.
func pageChangedMessage(payload map[string]any, consoleURL string) *notify.Message {
	watchID := stringPayload(payload, "watch_id")
	pageURL := stringPayload(payload, "url")
	changeKind := stringPayload(payload, "change_kind")
	statusCode := intPayload(payload, "status_code")
	similarity := floatPayload(payload, "similarity")

	title := "XLens 页面变更"
	if pageURL != "" {
		title += "：" + pageURL
	} else if watchID != "" {
		title += "：" + watchID
	}
	msg := &notify.Message{
		Event: "page_changed",
		Title: title,
		Lines: []string{
			fmt.Sprintf("监控：%s", watchID),
			fmt.Sprintf("URL：%s", pageURL),
			fmt.Sprintf("状态码：%d", statusCode),
			fmt.Sprintf("相似度：%.4f", similarity),
			fmt.Sprintf("变化类型：%s", changeKind),
		},
	}
	if consoleURL != "" {
		msg.URL = consoleURL + "/page-watches"
	}
	return msg
}

func stringPayload(payload map[string]any, key string) string {
	v, _ := payload[key].(string)
	return v
}

func intPayload(payload map[string]any, key string) int {
	switch v := payload[key].(type) {
	case int:
		return v
	case int64:
		return int(v)
	case float64:
		return int(v)
	}
	return 0
}

func floatPayload(payload map[string]any, key string) float64 {
	switch v := payload[key].(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	}
	return 0
}

// webhook/IM channels. Monitors are global (not project-scoped), so
// project-scoped channels are skipped.
func (s *NotificationService) NotifyIntel(ctx context.Context, m *monitor.Monitor, results []*monitor.Result) {
	channels, err := s.store.ListEnabledChannels(ctx)
	if err != nil || len(channels) == 0 || m == nil || len(results) == 0 {
		return
	}
	kindLabel := "GitHub 代码泄露"
	if m.Kind == monitor.KindCVE {
		kindLabel = "CVE 漏洞"
	}
	msg := notify.Message{
		Event: "intel_new",
		Title: fmt.Sprintf("XLens 情报监控发现新结果：%s", m.Name),
		Lines: []string{
			fmt.Sprintf("类型：%s", kindLabel),
			fmt.Sprintf("查询：%s", m.Query),
			fmt.Sprintf("新增：%d 条", len(results)),
		},
	}
	for i, r := range results {
		if i >= 10 {
			break
		}
		line := "· " + r.Title
		if r.Severity != "" {
			line = "· [" + r.Severity + "] " + r.Title
		}
		msg.Lines = append(msg.Lines, line)
	}
	if s.consoleURL != "" {
		msg.URL = s.consoleURL + "/intel"
	}
	for _, ch := range channels {
		if ch.ProjectID != "" {
			continue
		}
		subscribed := false
		for _, ev := range ch.Events {
			if ev == "intel_new" {
				subscribed = true
				break
			}
		}
		if !subscribed {
			continue
		}
		if err := notify.SendWithRules(ctx, s.http, ch.Kind, ch.Config, msg, s.outbound); err != nil {
			s.log.Warn("intel notification delivery failed", "channel", ch.ID, "kind", ch.Kind, "err", err)
		}
	}
}

func (s *NotificationService) scanURL(id string, seq int) string {
	if s.consoleURL == "" {
		return ""
	}
	ref := id
	if seq > 0 {
		ref = fmt.Sprint(seq)
	}
	return s.consoleURL + "/tasks/detail/" + ref
}

func (s *NotificationService) normalize(req NotificationChannelRequest) (*model.NotificationChannel, error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, contract.Invalid("name is required")
	}
	if !isNotifyKind(req.Kind) {
		return nil, contract.Invalid(fmt.Sprintf("unknown kind %q (supported: %s)", req.Kind, strings.Join(notify.Kinds(), ", ")))
	}
	if len(req.Config) == 0 {
		return nil, contract.Invalid("config is required")
	}
	if err := notify.ValidateConfig(req.Kind, req.Config); err != nil {
		return nil, contract.Invalid(err.Error())
	}
	events := normalizeEvents(req.Events)
	if len(events) == 0 {
		return nil, contract.Invalid("at least one event is required (" + strings.Join(eventCatalog, ", ") + ")")
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	return &model.NotificationChannel{
		Name:      strings.TrimSpace(req.Name),
		Kind:      req.Kind,
		Config:    req.Config,
		Events:    events,
		Enabled:   enabled,
		ProjectID: strings.TrimSpace(req.ProjectID),
	}, nil
}

func normalizeEvents(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range in {
		e = strings.TrimSpace(e)
		if e == "" || seen[e] || !containsStr(eventCatalog, e) {
			continue
		}
		seen[e] = true
		out = append(out, e)
	}
	return out
}

func isNotifyKind(k string) bool { return containsStr(notify.Kinds(), k) }

func containsStr(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func atoi(s string) (int, error) {
	n := 0
	if s == "" {
		return 0, fmt.Errorf("empty")
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, fmt.Errorf("not a number")
		}
		n = n*10 + int(r-'0')
	}
	return n, nil
}

// EventCatalog exposes the subscribable event types (REST/MCP meta).
func EventCatalog() []string { return append([]string(nil), eventCatalog...) }
