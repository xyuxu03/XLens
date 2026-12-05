package runtimecrawl

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"

	"github.com/xyuxu/xlens/internal/capability"
)

// launchParams is everything the browser runtime needs; launch happens once
// per Crawl call and shutdown is guaranteed by defer, on success or not.
type launchParams struct {
	chromePath  string
	proxy       string
	headers     map[string]string
	scope       *scope
	pageTimeout time.Duration
	clickIdle   time.Duration
	netIdle     time.Duration
}

// obsRequest is one observed browser request (Document/XHR/fetch/Script
// only). It deliberately holds NO body, NO headers, NO cookies: response
// payloads and secrets can never reach a CrawlResult or the log through
// this struct.
type obsRequest struct {
	url      string
	method   string
	rtype    proto.NetworkResourceType
	bodyKeys []string
	status   int
}

// candidate is one emission candidate produced by a visit. The adapter
// re-derives it at emit time (normalize + scope + gate + dedup) — the
// pre-emit third layer is defense in depth, never the only check.
type candidate struct {
	url      string
	method   string
	tag      string
	status   int
	bodyKeys []string
	forms    []capability.CrawlForm
}

// tagPriority orders within-visit dedup: when two observations describe the
// same URL+method, the richer one wins (a fetched document carries its
// status; a DOM link is the fallback).
var tagPriority = map[string]int{
	"document": 0,
	"xhr":      1,
	"fetch":    1,
	"script":   2,
	"form":     2,
	"route":    3,
	"popup":    4,
	"dom":      5,
}

// diagnostics are privacy-safe counters: they record WHAT happened, never
// WHICH content — no blocked URL, script URL or page text is logged, so
// query-string secrets or page data cannot leak into server logs.
type diagnostics struct {
	blockedScheme      int
	blockedOutOfScope  int
	crossOriginScripts int
	popupsClosed       int
	dialogsAccepted    int
}

// browserRuntime owns one throwaway Chrome: a single reused tab, the CDP
// Fetch gate (layer 2), network observation and the visit loop. The rod
// browser context is intentionally NOT the crawl context: on caller
// cancellation every CDP call would fail and the explicit close would
// no-op, leaking the Chrome process. shutdown is the single release path;
// launcher.Leakless covers orphan cases on hard exits.
type browserRuntime struct {
	log         *slog.Logger
	scope       *scope
	browser     *rod.Browser
	page        *rod.Page
	userData    string
	pageTimeout time.Duration
	clickIdle   time.Duration
	netIdle     time.Duration

	mu           sync.Mutex
	pending      map[proto.NetworkRequestID]*obsRequest
	inflight     map[proto.NetworkRequestID]struct{}
	bodyKeys     map[proto.NetworkRequestID][]string
	lastNet      time.Time
	blockedURLs  map[string]struct{}
	knownTargets map[proto.TargetTargetID]struct{}
	routeNotes   []string
	popupNotes   []string
	diag         diagnostics
}

// resolveChromePath finds the local Chrome/Chromium binary. Explicit config
// wins; otherwise the standard install paths via launcher.LookPath(). The
// adapter never downloads a browser — a missing binary is an explicit error.
func resolveChromePath(configured string) (string, error) {
	if configured != "" {
		info, err := os.Stat(configured)
		if err != nil || !info.Mode().IsRegular() {
			return "", fmt.Errorf("configured chrome binary %q is not a readable file", configured)
		}
		return configured, nil
	}
	if path, ok := launcher.LookPath(); ok {
		return path, nil
	}
	return "", errors.New("no chrome/chromium found on standard paths")
}

func launchRuntime(p launchParams, log *slog.Logger) (*browserRuntime, error) {
	chrome, err := resolveChromePath(p.chromePath)
	if err != nil {
		return nil, err
	}
	userData, err := os.MkdirTemp("", "xlens-runtimecrawl-*")
	if err != nil {
		return nil, fmt.Errorf("create user-data dir: %w", err)
	}
	l := launcher.New().
		Leakless(true).
		Headless(true).
		Bin(chrome).
		UserDataDir(userData).
		// Local-Chrome semantics shared with the katana hybrid engine and
		// the httpx screenshot flow: quiet, stable, session-isolated.
		Set("disable-gpu", "true").
		Set("disable-crash-reporter", "true").
		Set("disable-notifications", "true").
		Set("hide-scrollbars", "true").
		Set("mute-audio", "true").
		Set("window-size", "1080,1920").
		Delete("use-mock-keychain")
	// Linux root cannot use the sandbox (httpx MustDisableSandbox does the
	// same). It does NOT relax any web-security posture: no
	// --disable-web-security, no stealth flags, no MITM.
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		l = l.NoSandbox(true)
	}
	if p.proxy != "" {
		l = l.Proxy(p.proxy)
	}
	controlURL, err := l.Launch()
	if err != nil {
		_ = os.RemoveAll(userData)
		return nil, fmt.Errorf("launch chrome %q: %w", chrome, err)
	}
	browser := rod.New().ControlURL(controlURL)
	if err := browser.Connect(); err != nil {
		_ = os.RemoveAll(userData)
		return nil, fmt.Errorf("connect to chrome: %w", err)
	}
	rt := &browserRuntime{
		log:          log,
		scope:        p.scope,
		browser:      browser,
		userData:     userData,
		pageTimeout:  p.pageTimeout,
		clickIdle:    p.clickIdle,
		netIdle:      p.netIdle,
		pending:      make(map[proto.NetworkRequestID]*obsRequest),
		inflight:     make(map[proto.NetworkRequestID]struct{}),
		bodyKeys:     make(map[proto.NetworkRequestID][]string),
		blockedURLs:  make(map[string]struct{}),
		knownTargets: make(map[proto.TargetTargetID]struct{}),
	}
	if err := rt.wire(p.headers); err != nil {
		rt.shutdown()
		return nil, err
	}
	return rt, nil
}

// wire opens the crawl tab, installs the CDP Fetch gate and network
// listeners, sets extra headers (authenticated crawling) and the dialog
// mitigation. Everything is armed BEFORE any navigation so no request can
// bypass the gate.
func (rt *browserRuntime) wire(headers map[string]string) error {
	if err := (&proto.BrowserSetDownloadBehavior{Behavior: proto.BrowserSetDownloadBehaviorBehaviorDeny}).Call(rt.browser); err != nil {
		return fmt.Errorf("deny downloads: %w", err)
	}
	page, err := rt.browser.Page(proto.TargetCreateTarget{})
	if err != nil {
		return fmt.Errorf("open page target: %w", err)
	}
	rt.page = page
	rt.knownTargets[page.TargetID] = struct{}{}
	rt.markNet()

	page.EnableDomain(proto.PageEnable{})
	page.EnableDomain(proto.NetworkEnable{})
	// Headers: User-Agent rides the protocol-level override; everything
	// else becomes extra HTTP headers, exactly like the httpx screenshot
	// flow. Header values are never logged.
	var extra []string
	for k, v := range headers {
		name := strings.TrimSpace(k)
		value := strings.TrimSpace(v)
		if name == "" || value == "" {
			continue
		}
		if strings.EqualFold(name, "User-Agent") {
			if err := page.SetUserAgent(&proto.NetworkSetUserAgentOverride{UserAgent: value}); err != nil {
				return fmt.Errorf("set user agent: %w", err)
			}
			continue
		}
		extra = append(extra, name, value)
	}
	if len(extra) > 0 {
		if _, err := page.SetExtraHeaders(extra); err != nil {
			return fmt.Errorf("set extra headers: %w", err)
		}
	}
	// Layer 2 — the CDP Fetch request-stage gate. Every request pauses
	// here before it reaches the network and must be explicitly continued
	// or failed.
	if err := (&proto.FetchEnable{Patterns: []*proto.FetchRequestPattern{{
		URLPattern:   "*",
		RequestStage: proto.FetchRequestStageRequest,
	}}}).Call(page); err != nil {
		return fmt.Errorf("enable fetch gate: %w", err)
	}
	// Subscribe and run the event loops. In `go page.EachEvent(h)()` the
	// function value (the wait func returned by EachEvent) is evaluated at
	// the go statement, in THIS goroutine — the subscription is armed
	// synchronously, before any navigation, so no requestPaused event of
	// the first visit can race past the gate.
	go page.EachEvent(rt.onFetchRequestPaused)()
	go page.EachEvent(rt.onRequestWillBeSent)()
	go page.EachEvent(rt.onResponseReceived)()
	go page.EachEvent(rt.onLoadingFinished)()
	go page.EachEvent(rt.onLoadingFailed)()
	// Pages that alert()/confirm() would deadlock the click loop; auto
	// accepting is standard driver behavior (httpx does the same).
	go page.EachEvent(func(e *proto.PageJavascriptDialogOpening) {
		rt.countDialog()
		_ = proto.PageHandleJavaScriptDialog{Accept: true}.Call(page)
	})()
	return nil
}

// onFetchRequestPaused is the layer-2 request gate: non-HTTP(S) schemes
// (file://, chrome://, ws://, data:) and operator-excluded URLs fail before
// leaving the browser. Everything else continues, with NO response payload
// ever read.
func (rt *browserRuntime) onFetchRequestPaused(e *proto.FetchRequestPaused) {
	defer func() {
		// The gate must never die: a handler that skips its verdict would
		// hang every subsequent request until the page closes.
		if r := recover(); r != nil {
			rt.log.Debug("runtimecrawl: fetch gate panic recovered", "panic", fmt.Sprint(r))
			_ = proto.FetchContinueRequest{RequestID: e.RequestID}.Call(rt.page)
		}
	}()
	req := e.Request
	if req == nil {
		_ = proto.FetchFailRequest{RequestID: e.RequestID, ErrorReason: proto.NetworkErrorReasonBlockedByClient}.Call(rt.page)
		return
	}
	if blocked, outOfScope := rt.scope.gateBlocked(req.URL); blocked {
		rt.mu.Lock()
		rt.blockedURLs[req.URL] = struct{}{}
		if outOfScope {
			rt.diag.blockedOutOfScope++
		} else {
			rt.diag.blockedScheme++
		}
		rt.mu.Unlock()
		_ = proto.FetchFailRequest{RequestID: e.RequestID, ErrorReason: proto.NetworkErrorReasonBlockedByClient}.Call(rt.page)
		return
	}
	// While paused, extract BODY PARAMETER NAMES only (part of the dedup
	// key). The body itself is never retained, emitted or logged.
	if req.PostData != "" && e.NetworkID != "" {
		if keys := bodyParamKeys(requestContentType(req.Headers), req.PostData); len(keys) > 0 {
			rt.mu.Lock()
			if rec, ok := rt.pending[e.NetworkID]; ok {
				rec.bodyKeys = keys
			} else {
				rt.bodyKeys[e.NetworkID] = keys
			}
			rt.mu.Unlock()
		}
	}
	if err := (&proto.FetchContinueRequest{RequestID: e.RequestID}).Call(rt.page); err != nil {
		rt.log.Debug("runtimecrawl: continue request failed", "err", err.Error())
	}
}

// onRequestWillBeSent records tracked requests. Only Document, XHR, Fetch,
// Script and Preflight resource types are observed (the runtime surface;
// images/fonts/media only burn budget). Redirect legs reuse the same
// network request id, so the first leg owns the record.
func (rt *browserRuntime) onRequestWillBeSent(e *proto.NetworkRequestWillBeSent) {
	if e.Request == nil || e.RequestID == "" || !urlOK(e.Request.URL) {
		return
	}
	switch e.Type {
	case proto.NetworkResourceTypeDocument, proto.NetworkResourceTypeXHR,
		proto.NetworkResourceTypeFetch, proto.NetworkResourceTypeScript,
		proto.NetworkResourceTypePreflight:
	default:
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if _, exists := rt.pending[e.RequestID]; exists {
		return // redirect leg of an already tracked request
	}
	method := strings.ToUpper(e.Request.Method)
	if method == "" {
		method = "GET"
	}
	rec := &obsRequest{url: e.Request.URL, method: method, rtype: e.Type}
	if keys, ok := rt.bodyKeys[e.RequestID]; ok {
		rec.bodyKeys = keys
		delete(rt.bodyKeys, e.RequestID)
	}
	rt.pending[e.RequestID] = rec
	rt.inflight[e.RequestID] = struct{}{}
	rt.lastNet = time.Now()
}

func (rt *browserRuntime) onResponseReceived(e *proto.NetworkResponseReceived) {
	if e.RequestID == "" {
		return
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if rec, ok := rt.pending[e.RequestID]; ok {
		rec.status = e.Response.Status
	}
}

func (rt *browserRuntime) onLoadingFinished(e *proto.NetworkLoadingFinished) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.inflight, e.RequestID)
	rt.lastNet = time.Now()
}

func (rt *browserRuntime) onLoadingFailed(e *proto.NetworkLoadingFailed) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	delete(rt.inflight, e.RequestID)
	rt.lastNet = time.Now()
}

func (rt *browserRuntime) markNet() {
	rt.mu.Lock()
	rt.lastNet = time.Now()
	rt.mu.Unlock()
}

func (rt *browserRuntime) countDialog() {
	rt.mu.Lock()
	rt.diag.dialogsAccepted++
	rt.mu.Unlock()
}

// idleFor reports how long the tracked surface has been quiet: zero while
// any tracked request is in flight.
func (rt *browserRuntime) idleFor() time.Duration {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if len(rt.inflight) > 0 {
		return 0
	}
	return time.Since(rt.lastNet)
}

// waitIdle blocks until the network is quiet for the netIdle window or the
// wait window expires. "Still busy" after the window is a normal outcome on
// noisy pages and not an error; only ctx cancellation surfaces. Two quiet
// conditions: tracked requests all done, OR no network event of any kind for
// the fallback window — a renderer served from HTTP cache / back-forward
// cache can stop emitting Network.loadingFinished for old requests, and a
// stale in-flight entry must not wedge a page visit until its deadline.
// The fallback floor (3s) must stay comfortably above the click→CDP-event
// delivery latency, or a wait would exit while a click-triggered fetch is
// still being tracked and the visit would flush half a request chain.
func (rt *browserRuntime) waitIdle(ctx context.Context, window time.Duration) error {
	if window <= 0 {
		return nil
	}
	fallback := 3 * rt.netIdle
	if fallback < 3*time.Second {
		fallback = 3 * time.Second
	}
	deadline := time.Now().Add(window)
	for {
		if rt.idleFor() >= rt.netIdle || rt.quietFor() >= fallback {
			return nil
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil
		}
		sleep := 100 * time.Millisecond
		if remaining < sleep {
			sleep = remaining
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(sleep):
		}
	}
}

// startVisit opens a fresh in-flight window: requests a previous visit never
// completed (cache/bfcache quirks) are stale by definition and must not
// count against this visit's idle measurement. Their observation records
// stay in pending and flush with this visit.
func (rt *browserRuntime) startVisit() {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	rt.inflight = make(map[proto.NetworkRequestID]struct{})
	rt.lastNet = time.Now()
}

// quietFor reports time since the last network event of any kind, tracked
// or not.
func (rt *browserRuntime) quietFor() time.Duration {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return time.Since(rt.lastNet)
}

// gateBlockedURL reports whether the exact URL string was failed by the
// Fetch gate (the emit layer consults it as an extra belt).
func (rt *browserRuntime) gateBlockedURL(raw string) bool {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	_, ok := rt.blockedURLs[raw]
	return ok
}

// flushPending swaps out the observed-request buffer. It runs after each
// visit (including its interactions) so click-triggered XHRs land in the
// same deterministic batch.
func (rt *browserRuntime) flushPending() map[proto.NetworkRequestID]*obsRequest {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	flushed := rt.pending
	rt.pending = make(map[proto.NetworkRequestID]*obsRequest)
	return flushed
}

func (rt *browserRuntime) stats() diagnostics {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	return rt.diag
}

// shutdown is the ONLY Chrome release path, called deferred from Crawl:
// gate disabled, page closed, browser closed, temp profile removed.
func (rt *browserRuntime) shutdown() {
	if rt.page != nil {
		_ = (&proto.FetchDisable{}).Call(rt.page)
		_ = rt.page.Close()
	}
	if rt.browser != nil {
		_ = rt.browser.Close()
	}
	if rt.userData != "" {
		_ = os.RemoveAll(rt.userData)
	}
}

// visitReport is one finished page visit.
type visitReport struct {
	visitURL      string
	currentURL    string
	domForms      []capability.CrawlForm
	candidates    []candidate
	navCandidates []string
	clicksDone    int
}

// visit navigates one URL, snapshots the rendered DOM, waits for network
// idle, performs the bounded safe interactions, then flushes observations.
// Per-step waits bound the wall clock inside the caller's pageTimeout.
func (rt *browserRuntime) visit(ctx context.Context, visitURL *url.URL, clickBudget int) (*visitReport, error) {
	vctx, cancel := context.WithTimeout(ctx, rt.pageTimeout)
	defer cancel()
	vp := rt.page.Context(vctx)

	if clickBudget < 0 {
		clickBudget = 0
	}
	report := &visitReport{visitURL: visitURL.String(), currentURL: visitURL.String()}

	if err := vp.Navigate(visitURL.String()); err != nil {
		return nil, fmt.Errorf("navigate: %w", err)
	}
	// Fresh in-flight window for THIS visit: leftovers from a previous one
	// (cache/bfcache quirks) are stale and must not wedge the idle wait.
	rt.startVisit()
	if err := rt.waitIdle(vctx, rt.pageTimeout); err != nil {
		return nil, err
	}
	// Post-navigation URL accounts for redirects (the document record and
	// form attachment live at the RENDERED page, not the entry).
	currentU := visitURL
	if info, err := vp.Info(); err == nil && urlOK(info.URL) {
		if cu, ok := normalizeURL(info.URL); ok {
			report.currentURL = cu.String()
			currentU = cu
		}
	}

	// One DOM snapshot feeds both the interaction batch and extraction.
	// pageURL is the RENDERED page URL: same-page hash-route detection and
	// form-action fallbacks compare against what the browser actually shows.
	dom := rt.snapshot(vp, currentU)
	report.clicksDone = rt.interact(vctx, vp, visitURL, dom.clicks[:min(clickBudget, len(dom.clicks))])
	rt.absorbDOM(report, dom)
	rt.absorbNetwork(report)
	finalize(report)
	return report, nil
}

// snapshot pulls the pierced DOM tree. DOMGetDocument is a DOM-domain call
// and never evaluates page JavaScript; pierce covers shadow roots.
func (rt *browserRuntime) snapshot(page *rod.Page, visitURL *url.URL) *domExtract {
	depth := -1
	res, err := (&proto.DOMGetDocument{Depth: &depth, Pierce: true}).Call(page)
	if err != nil {
		rt.log.Debug("runtimecrawl: dom snapshot failed", "err", err.Error())
		return &domExtract{}
	}
	return extractDOM(res.Root, visitURL, true)
}

// interact executes the deterministic click batch: candidates come from
// the DOM snapshot in stable id order; each click is followed by an idle
// wait. Hash-route changes keep the live DOM (same document, node ids stay
// valid). A click that causes a FULL navigation is recorded and rolled
// back, and the batch ends there — after a document swap the snapshot's
// backend node ids are stale by definition. Popups a click opened are
// recorded and closed.
func (rt *browserRuntime) interact(ctx context.Context, page *rod.Page, visitURL *url.URL, targets []clickTarget) int {
	visitBase := visitURL.String()
	done := 0
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		before := rt.currentPageURL(page, visitURL)
		if err := rt.clickNode(page, target.node); err != nil {
			rt.log.Debug("runtimecrawl: click failed", "reason", target.reason, "err", err.Error())
			continue
		}
		done++
		if err := rt.waitIdle(ctx, rt.clickIdle); err != nil {
			break
		}
		after := rt.currentPageURL(page, visitURL)
		if after != before && urlOK(after) {
			rt.mu.Lock()
			rt.routeNotes = append(rt.routeNotes, after)
			rt.mu.Unlock()
		}
		for _, popup := range rt.closeNewPopups() {
			rt.mu.Lock()
			rt.popupNotes = append(rt.popupNotes, popup)
			rt.mu.Unlock()
		}
		if ctx.Err() != nil {
			break
		}
		if after == visitBase || after == before {
			continue
		}
		afterU, okA := normalizeURL(after)
		baseU, okB := normalizeURL(visitBase)
		if okA && okB && afterU.String() == baseU.String() {
			continue // hash-route change: same document, keep clicking
		}
		// Full navigation away: restore the entry URL so the visit ends at
		// a known page. The remaining snapshot targets are stale (new
		// document, new node ids); the batch ends intentionally rather than
		// clicking arbitrary nodes of the swapped document.
		if err := page.Navigate(visitBase); err != nil {
			break
		}
		rt.startVisit()
		if err := rt.waitIdle(ctx, rt.clickIdle); err != nil {
			break
		}
		break // deterministic end of this page's interaction batch
	}
	return done
}

// currentPageURL reads the live page URL, falling back on errors during
// navigation races.
func (rt *browserRuntime) currentPageURL(page *rod.Page, fallback *url.URL) string {
	if info, err := page.Info(); err == nil && urlOK(info.URL) {
		return info.URL
	}
	return fallback.String()
}

// closeNewPopups closes every target a click opened (window.open,
// target=_blank). The popup URL is returned first: window.open endpoints
// (help consoles, admin panels) are real app surface. New targets cannot be
// prevented outright; closing them is the bounded, release-oriented answer.
func (rt *browserRuntime) closeNewPopups() []string {
	pages, err := rt.browser.Pages()
	if err != nil {
		return nil
	}
	var opened []string
	for _, p := range pages {
		if p == nil {
			continue
		}
		rt.mu.Lock()
		_, known := rt.knownTargets[p.TargetID]
		rt.mu.Unlock()
		if known {
			continue
		}
		target := ""
		if info, ierr := p.Info(); ierr == nil {
			target = info.URL
		}
		if err := p.Close(); err == nil {
			rt.mu.Lock()
			rt.diag.popupsClosed++
			rt.mu.Unlock()
			if urlOK(target) {
				opened = append(opened, target)
			}
		}
	}
	return opened
}

func urlOK(raw string) bool {
	_, ok := normalizeURL(raw)
	return ok
}

// clickNode performs a real left click at the element center via pure
// input primitives (DOMScrollIntoViewIfNeeded + GetContentQuads + Mouse
// events); rod's high-level Element API is bypassed so NO page JavaScript
// is evaluated for targeting.
func (rt *browserRuntime) clickNode(page *rod.Page, node proto.DOMBackendNodeID) error {
	if err := (&proto.DOMScrollIntoViewIfNeeded{BackendNodeID: node}).Call(page); err != nil {
		return err
	}
	quads, err := (&proto.DOMGetContentQuads{BackendNodeID: node}).Call(page)
	if err != nil {
		return err
	}
	if len(quads.Quads) == 0 || len(quads.Quads[0]) < 8 {
		return errors.New("element has no visible box")
	}
	x, y := quadCenter(quads.Quads[0])
	if x <= 0 && y <= 0 {
		return errors.New("element center is not on screen")
	}
	if err := page.Mouse.MoveTo(proto.NewPoint(x, y)); err != nil {
		return err
	}
	return page.Mouse.Click(proto.InputMouseButtonLeft, 1)
}

// quadCenter returns the centroid of a quad (x,y pairs).
func quadCenter(quad proto.DOMQuad) (float64, float64) {
	var sumX, sumY float64
	points := len(quad) / 2
	if points > 4 {
		points = 4
	}
	if points == 0 {
		return 0, 0
	}
	for i := 0; i < points; i++ {
		sumX += quad[2*i]
		sumY += quad[2*i+1]
	}
	return sumX / float64(points), sumY / float64(points)
}

// absorbDOM merges DOM observations into the report: link candidates and
// the nav candidates used to extend the frontier (DOM links plus click
// routes/popups). Routes and popups missing from the link set become their
// own emission candidates. Form structures are stashed on the report; the
// finalize step attaches them to the document record of the rendered page.
func (rt *browserRuntime) absorbDOM(report *visitReport, dom *domExtract) {
	for _, link := range dom.links {
		report.candidates = append(report.candidates, candidate{url: link, method: "GET", tag: "dom"})
	}
	report.navCandidates = append(report.navCandidates, dom.links...)

	rt.mu.Lock()
	routes := rt.routeNotes
	rt.routeNotes = nil
	popups := rt.popupNotes
	rt.popupNotes = nil
	rt.mu.Unlock()

	linkSet := make(map[string]struct{}, len(dom.links))
	for _, l := range dom.links {
		linkSet[l] = struct{}{}
	}
	for _, route := range routes {
		report.navCandidates = append(report.navCandidates, route)
		if _, clash := linkSet[route]; !clash {
			report.candidates = append(report.candidates, candidate{url: route, method: "GET", tag: "route"})
			linkSet[route] = struct{}{}
		}
	}
	for _, popup := range popups {
		report.navCandidates = append(report.navCandidates, popup)
		if _, clash := linkSet[popup]; !clash {
			report.candidates = append(report.candidates, candidate{url: popup, method: "GET", tag: "popup"})
			linkSet[popup] = struct{}{}
		}
	}

	for _, f := range dom.forms {
		report.domForms = append(report.domForms, capability.CrawlForm{
			Method:     f.method,
			Action:     f.action,
			Enctype:    f.enctype,
			Parameters: append([]string(nil), f.params...),
		})
		// The form's ACTION endpoint is a separate surface candidate —
		// unless it names a destructive action: those stay visible in the
		// document's Forms metadata but never become standalone endpoints
		// downstream stages might touch.
		if urlOK(f.action) && !dangerousURL(mustParse(f.action)) {
			report.candidates = append(report.candidates, candidate{url: f.action, method: f.method, tag: "form"})
		}
	}
}

func mustParse(raw string) *url.URL {
	u, _ := normalizeURL(raw)
	if u == nil {
		return &url.URL{}
	}
	return u
}

// absorbNetwork converts flushed request observations into candidates.
// Gate-blocked URLs are dropped; cross-origin SCRIPT loads are counted as
// diagnostics only (a page's CDN scripts must never become formal crawl
// assets — the emit layer re-derives the scope verdict anyway).
func (rt *browserRuntime) absorbNetwork(report *visitReport) {
	for _, rec := range rt.flushPending() {
		if rt.gateBlockedURL(rec.url) {
			continue
		}
		tag := ""
		switch rec.rtype {
		case proto.NetworkResourceTypeDocument:
			tag = "document"
		case proto.NetworkResourceTypeXHR:
			tag = "xhr"
		case proto.NetworkResourceTypeFetch:
			tag = "fetch"
		case proto.NetworkResourceTypeScript, proto.NetworkResourceTypePreflight:
			tag = "script"
		default:
			continue // tracked types only
		}
		if rec.rtype == proto.NetworkResourceTypeScript {
			if u, ok := normalizeURL(rec.url); ok && !rt.scope.allow(u) {
				rt.mu.Lock()
				rt.diag.crossOriginScripts++
				rt.mu.Unlock()
			}
		}
		report.candidates = append(report.candidates, candidate{
			url: rec.url, method: rec.method, tag: tag, status: rec.status,
			bodyKeys: rec.bodyKeys,
		})
	}
}

// requestContentType pulls the content-type from CDP request headers as a
// plain string.
func requestContentType(headers proto.NetworkHeaders) string {
	if headers == nil {
		return ""
	}
	for name, value := range headers {
		if strings.EqualFold(name, "Content-Type") {
			return value.Str()
		}
	}
	return ""
}

// finalize dedups candidates within the visit: same URL+method keeps the
// highest-priority (richest) observation, attaches the page's forms to the
// document record of the rendered page, synthesizes that document record
// when the browser served it from cache (no network event), and sorts the
// result deterministically.
func finalize(report *visitReport) {
	sort.SliceStable(report.candidates, func(i, j int) bool {
		if report.candidates[i].url != report.candidates[j].url {
			return report.candidates[i].url < report.candidates[j].url
		}
		if report.candidates[i].method != report.candidates[j].method {
			return report.candidates[i].method < report.candidates[j].method
		}
		return report.candidates[i].tag < report.candidates[j].tag
	})
	sort.SliceStable(report.navCandidates, func(i, j int) bool {
		return report.navCandidates[i] < report.navCandidates[j]
	})
	out := report.candidates[:0]
	type ident struct{ url, method string }
	best := make(map[ident]int) // ident -> index in out
	for _, c := range report.candidates {
		u, ok := normalizeForTag(c.tag, c.url)
		if !ok {
			continue
		}
		c.url = u.String()
		if c.method == "" {
			c.method = "GET"
		}
		id := ident{url: c.url, method: c.method}
		if idx, seen := best[id]; seen {
			if tagPriority[c.tag] < tagPriority[out[idx].tag] {
				out[idx] = c
			}
			continue
		}
		best[id] = len(out)
		out = append(out, c)
	}

	// Ensure the rendered page has a document record: attach forms to it
	// when it exists, synthesize it (status from any same-URL observation)
	// when the browser served the document from cache or the visit landed
	// on a link-only page.
	if u, ok := normalizeURL(report.currentURL); ok {
		docURL := u.String()
		for i := range out {
			if out[i].url == docURL && out[i].tag == "document" {
				out[i].forms = append(out[i].forms, report.domForms...)
				report.candidates = out
				return
			}
		}
		doc := candidate{url: docURL, method: "GET", tag: "document", status: domStatusOf(out, docURL)}
		doc.forms = append(doc.forms, report.domForms...)
		out = append(out, doc)
	}
	report.candidates = out
}

// domStatusOf finds a known status for a synthesized document candidate.
func domStatusOf(candidates []candidate, url string) int {
	for _, c := range candidates {
		if c.url == url && c.status > 0 {
			return c.status
		}
	}
	return 0
}
