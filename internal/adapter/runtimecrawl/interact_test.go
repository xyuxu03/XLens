package runtimecrawl

import (
	"testing"

	"github.com/go-rod/rod/lib/proto"
	"github.com/stretchr/testify/require"
)

func TestDangerText(t *testing.T) {
	blocked := []string{
		"Logout", "Log Out", "注销", "删除用户", "停用服务", "重置配置",
		"Remove this item", "btn-delete", "Destroy session!",
		"signoutnow", "Uninstall the node",
	}
	for _, s := range blocked {
		require.True(t, dangerText(s), "%q must be flagged", s)
	}
	// False positives are possible (_skill_, border) and acceptable, but
	// common nav labels must NOT be flagged.
	allowed := []string{
		"Dashboard", "Settings", "用户管理", "Docs and help",
		"Overview", "Pricing",
	}
	for _, s := range allowed {
		require.False(t, dangerText(s), "%q must not be flagged", s)
	}
}

func TestDangerNameAndTextScansAttributes(t *testing.T) {
	require.False(t, dangerNameAndText("Details", map[string]string{"class": "tab", "id": "tab-details"}))
	require.True(t, dangerNameAndText("Details", map[string]string{"class": "tab", "aria-label": "Delete account"}))
	require.True(t, dangerNameAndText("", map[string]string{"data-action": "logout"}))
	require.True(t, dangerNameAndText("Exit safe mode?", map[string]string{}))
	// The style attribute is excluded: "color:#de1" must not trip "delete".
	require.False(t, dangerNameAndText("Panel", map[string]string{"style": "padding:1em", "class": "tab"}))
}

func TestSafeClickIntent(t *testing.T) {
	// ARIA roles that mean tab/menu.
	require.True(t, safeClickIntent("div", "tab", "", false))
	require.True(t, safeClickIntent("li", "menuitem", "", false))
	// <summary> discloses pure-CSS sections.
	require.True(t, safeClickIntent("summary", "", "", false))
	// Same-page hash routes (SPA routers).
	require.True(t, safeClickIntent("a", "", "", true))
	// Token-based menu components without ARIA.
	require.True(t, safeClickIntent("button", "", "menu-item primary", false))
	require.True(t, safeClickIntent("a", "", "nav-link ", false))

	// State-mutating widgets and random containers stay untouched.
	require.False(t, safeClickIntent("div", "", "card", false))
	// "tab" must not collapse into "table".
	require.False(t, safeClickIntent("table", "", "table-striped", false))
	require.False(t, safeClickIntent("button", "", "clear", false))
	require.False(t, safeClickIntent("a", "", "", false), "plain cross-page anchors are not clicks; they are navigations")

	// switch/checkbox roles toggle server state and are excluded even though
	// they are menu-like.
	require.False(t, safeClickIntent("div", "switch", "", false))
	require.False(t, safeClickIntent("div", "menuitemcheckbox", "", false))
}

// domNode builds a minimal element node for extraction tests.
func domNode(localName string, attrs []string, children ...*proto.DOMNode) *proto.DOMNode {
	return &proto.DOMNode{
		NodeType:   elementNode,
		NodeName:   "#" + localName,
		LocalName:  localName,
		Attributes: attrs,
		Children:   children,
	}
}

func textChild(value string) *proto.DOMNode {
	return &proto.DOMNode{NodeType: textNode, NodeValue: value, NodeName: "#text"}
}

func attrPairs(pairs ...string) []string {
	return pairs
}

func renderedDOM(children ...*proto.DOMNode) *proto.DOMNode {
	return &proto.DOMNode{
		NodeType:  elementNode,
		NodeName:  "#document",
		LocalName: "#document",
		Children:  children,
	}
}

func TestExtractDOMLinksFormsAndSafeClicks(t *testing.T) {
	pageURL := mustURL(t, "http://example.com/app")
	dom := renderedDOM(
		domNode("nav", nil,
			domNode("a", attrPairs("href", "/docs"), textChild("Docs")),
			// Same-page hash route: click candidate.
			domNode("a", attrPairs("href", "#/settings"), textChild("Settings")),
			// role=tab revealing lazy content: click candidate.
			domNode("div", attrPairs("role", "tab"), textChild("Lazy tab")),
			// Danger click intent is excluded even with a safe role.
			domNode("div", attrPairs("role", "tab", "aria-label", "Logout"), textChild("Bye")),
			// Token menu item.
			domNode("span", attrPairs("class", "menu-item"), textChild("Help menu")),
			// table must not match the tab token.
			domNode("div", attrPairs("class", "table-actions"), textChild("Grid")),
		),
		domNode("form", attrPairs("action", "/session", "method", "post", "enctype", "multipart/form-data"),
			domNode("input", attrPairs("name", "username")),
			domNode("input", attrPairs("name", "password", "type", "password")),
			// A button inside a form can submit it: never clicked, and its
			// name is a form parameter.
			domNode("button", attrPairs("name", "submit_btn", "type", "submit"), textChild("Go")),
		),
		// Destructive anchors are still links (passive surface) but they
		// must never become click candidates.
		domNode("a", attrPairs("href", "/admin/logout"), textChild("Log out")),
	)

	ex := extractDOM(dom, pageURL, true)
	require.Contains(t, ex.links, "http://example.com/docs")
	require.Contains(t, ex.links, "http://example.com/admin/logout")
	// Hash-route anchors resolve to the page URL itself (fragments are
	// dropped from asset links); the ROUTE identity surfaces when the
	// interaction engine clicks the anchor and observes the live location.
	require.Contains(t, ex.links, "http://example.com/app")
	require.Len(t, ex.forms, 1)
	require.Equal(t, domForm{
		method:  "POST",
		action:  "http://example.com/session",
		enctype: "multipart/form-data",
		params:  []string{"username", "password", "submit_btn"},
	}, ex.forms[0])

	byReason := map[proto.DOMBackendNodeID]string{}
	for _, c := range ex.clicks {
		byReason[c.node] = c.reason
	}
	// Exactly the three safe candidates: the hash route, the tab, the
	// menu-item span. Logout and the submit button must be absent.
	require.Len(t, ex.clicks, 3, "click candidates: %v", byReason)
	require.NotEmpty(t, byReason)
}

func TestExtractDOMIncludesButtonTabOutsideForm(t *testing.T) {
	pageURL := mustURL(t, "http://example.com/app")
	button := domNode("button", attrPairs("id", "users", "role", "tab"), textChild("Users"))
	ex := extractDOM(renderedDOM(button), pageURL, true)
	require.Len(t, ex.clicks, 1)
	require.Equal(t, button.BackendNodeID, ex.clicks[0].node)
	require.Equal(t, "button", ex.clicks[0].reason)
}

func TestExtractDOMShadowRootAndTemplate(t *testing.T) {
	pageURL := mustURL(t, "http://example.com/")
	inner := &proto.DOMNode{
		NodeType: elementNode, NodeName: "#div", LocalName: "div",
		Attributes: []string{"role", "tab"},
	}
	host := domNode("my-widget", nil)
	host.ShadowRoots = []*proto.DOMNode{
		{NodeType: elementNode, NodeName: "#shadow-root", LocalName: "shadow", Children: []*proto.DOMNode{inner}},
	}
	// CDP shape: a <template> node's children live in TemplateContent
	// (inert nodes), not in Children.
	tpl := domNode("template", nil)
	tpl.TemplateContent = &proto.DOMNode{
		NodeType:  elementNode,
		NodeName:  "#document-fragment",
		LocalName: "#document-fragment",
		Children: []*proto.DOMNode{
			domNode("a", attrPairs("href", "/tplroute"), textChild("Template link")),
			domNode("div", attrPairs("role", "tab"), textChild("In template")),
		},
	}
	dom := renderedDOM(host, tpl)

	ex := extractDOM(dom, pageURL, true)
	// Links inside template content count (apps pre-render routes there)…
	require.Contains(t, ex.links, "http://example.com/tplroute")
	// …and the shadow root's tab is a real interactable element…
	require.Len(t, ex.clicks, 1)
	require.Equal(t, inner.BackendNodeID, ex.clicks[0].node)
	// …but nothing inside an inert template is clickable.
	for _, c := range ex.clicks {
		require.Equal(t, inner.BackendNodeID, c.node)
	}
}

func TestExtractDOMFormDefaultsAndDangerousAction(t *testing.T) {
	pageURL := mustURL(t, "http://example.com/settings")
	dom := renderedDOM(
		// No action/method: submits to the current URL via GET per HTML.
		domNode("form", nil, domNode("input", attrPairs("name", "q"))),
		// javascript: action falls back to the current URL too.
		domNode("form", attrPairs("action", "javascript:void(0)", "method", "POST"),
			domNode("input", attrPairs("name", "otp"))),
		domNode("form", attrPairs("action", "/account/delete"), domNode("input", attrPairs("name", "confirm"))),
	)
	ex := extractDOM(dom, pageURL, true)
	require.Len(t, ex.forms, 3)
	require.Equal(t, "http://example.com/settings", ex.forms[0].action)
	require.Equal(t, "GET", ex.forms[0].method)
	require.Equal(t, "http://example.com/settings", ex.forms[1].action)
	require.Equal(t, "POST", ex.forms[1].method)
	require.Equal(t, "http://example.com/account/delete", ex.forms[2].action)
}

func TestExtractDOMBoundsLargeTrees(t *testing.T) {
	// A pathological DOM (e.g. a listing page with millions of nodes) must
	// not exhaust memory or time: the walk stops at the node bound.
	pageURL := mustURL(t, "http://example.com/")
	big := renderedDOM()
	child := domNode("a", attrPairs("href", "#"), textChild("x"))
	chain := func(parent *proto.DOMNode, n int) {
		cur := parent
		for i := 0; i < n; i++ {
			next := domNode("div", nil)
			if i == n-1 {
				next.Children = []*proto.DOMNode{child}
			}
			cur.Children = append(cur.Children, next)
			cur = next
		}
	}
	chain(big, maxNodesPerExtract*2)
	ex := extractDOM(big, pageURL, true)
	require.LessOrEqual(t, len(ex.links), 1)
}
