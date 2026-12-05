package runtimecrawl

import (
	"net/url"
	"sort"
	"strings"

	"github.com/go-rod/rod/lib/proto"
)

// domExtract is what one rendered page yields: same-origin link candidates
// (queue extension), form structures (passive intelligence — never filled,
// never submitted) and bounded click candidates for the interaction engine.
// Extraction reads the CDP DOMNode tree (DOMGetDocument, pierce: true, so
// shadow roots are included) and never executes page JavaScript.
type domExtract struct {
	links  []string
	forms  []domForm
	clicks []clickTarget
}

type domForm struct {
	method  string
	action  string
	enctype string
	params  []string
}

// clickTarget is one pre-vetted interaction: a backend node id plus the
// reason it was selected (kept in logs instead of the element's text, which
// may contain page content).
type clickTarget struct {
	node   proto.DOMBackendNodeID
	reason string
}

// elementNode / textNode are DOM nodeType constants.
const (
	elementNode = 1
	textNode    = 3
)

// maxNodesPerExtract bounds the walk. Chrome can produce very large node
// trees on listing pages; the walk degrades gracefully by stopping at the
// bound rather than OOM-ing the host.
const maxNodesPerExtract = 20000

type walkFrame struct {
	node       *proto.DOMNode
	inForm     bool
	allowClick bool
	form       *domForm
}

// extractDOM walks the rendered main-frame DOM (shadow roots included,
// iframes excluded — their content is a separate document whose requests are
// observed at the network layer) and collects links, forms and click
// candidates. base is the document's own base URL (root BaseURL, which
// accounts for <base href>), fallback pageURL.
func extractDOM(root *proto.DOMNode, pageURL *url.URL, formExtraction bool) *domExtract {
	out := &domExtract{}
	if root == nil {
		return out
	}
	base := pageURL
	if root.BaseURL != "" {
		if u, ok := resolveURL(pageURL, root.BaseURL); ok {
			base = u
		}
	}
	seen := 0
	stack := []walkFrame{{node: root, allowClick: true}}
	for len(stack) > 0 && seen < maxNodesPerExtract {
		fr := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		node := fr.node
		if node == nil {
			continue
		}
		seen++
		attrs := attrMap(node)
		tag := strings.ToLower(node.LocalName)

		switch tag {
		case "a", "area":
			if href, ok := attrs["href"]; ok {
				if u, ok := resolveURL(base, href); ok {
					out.links = append(out.links, u.String())
					if fr.allowClick && !fr.inForm && clickEligible(node, tag, attrs, u, pageURL) {
						out.clicks = append(out.clicks, clickTarget{node: node.BackendNodeID, reason: "anchor"})
					}
				}
			}
		case "form":
			if formExtraction && !fr.inForm {
				form := domForm{
					method:  strings.ToUpper(strings.TrimSpace(attrs["method"])),
					enctype: strings.TrimSpace(attrs["enctype"]),
					action:  "",
				}
				if form.method == "" {
					form.method = "GET"
				}
				if action, ok := attrs["action"]; ok {
					if u, ok := resolveURL(base, action); ok {
						form.action = u.String()
					}
				}
				if form.action == "" {
					// HTML: a form without action (or a failed resolution
					// of a javascript: action) submits to the current URL.
					form.action = pageURL.String()
				}
				out.forms = append(out.forms, form)
				// Walk INSIDE the form with the form open: its inputs become
				// parameters, and nothing inside is clickable (even a
				// <button> inside a form can submit it).
				formCtx := walkFrame{inForm: true, form: &out.forms[len(out.forms)-1]}
				stack = pushChildren(stack, formCtx, node)
				continue
			}
		case "input", "select", "textarea", "button":
			if fr.form != nil && fr.inForm {
				if name := strings.TrimSpace(attrs["name"]); name != "" {
					fr.form.params = appendUnique(fr.form.params, name)
				}
			}
			// Buttons outside a form are safe menu/tab candidates just like
			// divs with the same role. The special form-input branch above
			// must not suppress them; buttons inside a form stay unclicked.
			if tag == "button" && fr.allowClick && !fr.inForm && clickEligible(node, tag, attrs, nil, pageURL) {
				out.clicks = append(out.clicks, clickTarget{node: node.BackendNodeID, reason: "button"})
			}
		case "summary":
			if fr.allowClick && !fr.inForm && clickEligible(node, tag, attrs, nil, pageURL) {
				out.clicks = append(out.clicks, clickTarget{node: node.BackendNodeID, reason: "summary"})
			}
		default:
			if fr.allowClick && !fr.inForm && clickEligible(node, tag, attrs, nil, pageURL) {
				out.clicks = append(out.clicks, clickTarget{node: node.BackendNodeID, reason: "role-or-token"})
			}
		}

		stack = pushChildren(stack, fr, node)
	}
	sort.SliceStable(out.clicks, func(i, j int) bool { return out.clicks[i].node < out.clicks[j].node })
	return out
}

// pushChildren walks node's children, shadow roots and pseudo elements in
// DOCUMENT order (pushed reversed so the LIFO stack pops them in order),
// plus inert <template> content with clicks disabled. The frame's own
// settings (in-form context, click permission, open form) carry down.
func pushChildren(stack []walkFrame, fr walkFrame, node *proto.DOMNode) []walkFrame {
	if node == nil {
		return stack
	}
	kids := childrenOf(node)
	for i := len(kids) - 1; i >= 0; i-- {
		stack = append(stack, walkFrame{node: kids[i], inForm: fr.inForm, allowClick: fr.allowClick, form: fr.form})
	}
	if node.TemplateContent != nil {
		stack = append(stack, walkFrame{node: node.TemplateContent, inForm: fr.inForm, allowClick: false, form: fr.form})
	}
	return stack
}

// childrenOf yields the DOM subtrees to walk per node: regular children,
// shadow roots (interactive — clickable UI lives there) and pseudo elements
// (never clickable). Template content is queued separately by pushChildren
// with clicks disabled: apps pre-render route templates inside <template>,
// and those nodes exist but cannot receive input.
func childrenOf(node *proto.DOMNode) []*proto.DOMNode {
	if node == nil {
		return nil
	}
	n := len(node.Children) + len(node.ShadowRoots) + len(node.PseudoElements)
	out := make([]*proto.DOMNode, 0, n)
	out = append(out, node.Children...)
	out = append(out, node.ShadowRoots...)
	return append(out, node.PseudoElements...)
}

// attrMap flattens the [name1, value1, ...] attribute array of a DOMNode.
func attrMap(node *proto.DOMNode) map[string]string {
	attrs := make(map[string]string, len(node.Attributes)/2+1)
	for i := 0; i+1 < len(node.Attributes); i += 2 {
		attrs[strings.ToLower(node.Attributes[i])] = node.Attributes[i+1]
	}
	return attrs
}

// clickEligible decides whether a rendered element becomes a click
// candidate: a safe tab/menu intent (role, summary, same-page hash route or
// tab/menu token) AND no danger marker in its text or attributes. resolved
// is nil for non-anchor elements.
func clickEligible(node *proto.DOMNode, tag string, attrs map[string]string, resolved, pageURL *url.URL) bool {
	hrefSamePage := false
	if resolved != nil && pageURL != nil {
		hrefSamePage = samePage(resolved, pageURL)
	}
	role := strings.ToLower(strings.TrimSpace(attrs["role"]))
	tokenHint := attrs["class"] + " " + attrs["id"]
	if !safeClickIntent(tag, role, tokenHint, hrefSamePage) {
		return false
	}
	if dangerNameAndText(directText(node), attrs) {
		return false
	}
	if resolved != nil && dangerousURL(resolved) {
		return false
	}
	return true
}

// directText folds the immediate text children of node. Grandchildren text
// is skipped: the walker deliberately does not recurse over the whole
// subtree for danger matching (bounded, and inner links carry their own
// checks).
func directText(node *proto.DOMNode) string {
	if node == nil {
		return ""
	}
	var b strings.Builder
	for _, child := range node.Children {
		if child != nil && child.NodeType == textNode {
			b.WriteString(child.NodeValue)
			b.WriteByte(' ')
		}
	}
	return b.String()
}

// samePage reports whether target differs from page only by fragment (hash
// routes: #/settings on the current document).
func samePage(target, page *url.URL) bool {
	if target == nil || page == nil {
		return false
	}
	t := *target
	p := *page
	t.Fragment, t.RawFragment = "", ""
	p.Fragment, p.RawFragment = "", ""
	return t.String() == p.String()
}

// appendUnique appends v when missing (order preserved).
func appendUnique(list []string, v string) []string {
	for _, x := range list {
		if x == v {
			return list
		}
	}
	return append(list, v)
}
