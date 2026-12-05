package runtimecrawl

import (
	"net/url"
	"regexp"
	"strings"
)

// dangerWords name actions that mutate or destroy: sessions, data, or state.
// Any click candidate or navigation candidate whose text, attribute values
// or URL path/query contains one of these words is skipped. Substring
// matching is deliberate: "btn-delete-account" must block even though
// "delete" is not a standalone token. Over-blocking a harmless element is a
// safe-direction false positive; under-blocking a destructive one is not.
var dangerWords = []string{
	"logout", "log-out", "logoff", "log-off", "signout", "sign-out", "signoff",
	"delete", "destroy", "remove", "truncate", "drop",
	"reset", "revoke", "recycle", "purge", "wipe",
	"unsubscribe", "uninstall", "unregister", "deregister", "disable",
	"kill", "terminate", "shutdown", "reboot", "exit", "quit", "format",
	// zh.EN destructive labels commonly used in domestic admin consoles.
	"退出", "注销", "删除", "卸载", "重置", "停用",
}

// dangerText reports whether a lowercase folded haystack contains a danger
// word. Case-insensitive by construction (ASCII); the zh terms are matched
// literally. Spaces fold to hyphens first so "Log Out" matches "log-out".
func dangerText(haystack string) bool {
	if haystack == "" {
		return false
	}
	lower := strings.ToLower(haystack)
	lower = strings.ReplaceAll(lower, " ", "-")
	for _, w := range dangerWords {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return false
}

// dangerNameAndText is the click-candidate verdict: the element's own text
// plus every attribute VALUE (names excluded) is scanned. Attribute values
// carry the real signal ("class=tab-danger", "data-action=logout"). The
// style attribute is skipped to avoid random color/font noise; everything
// else (id, class, title, aria-label, href, data-*) participates.
func dangerNameAndText(text string, attrs map[string]string) bool {
	if dangerText(text) {
		return true
	}
	for name, value := range attrs {
		if name == "style" {
			continue
		}
		if dangerText(value) {
			return true
		}
	}
	return false
}

// dangerousURL blocks FRONTIER NAVIGATION to destructive-looking GET
// endpoints (e.g. /admin/logout or /users/delete/3). The path AND query are
// both scanned: query-driven actions (GET /admin?action=logout) are just as
// destructive. Such URLs are still emitted as passive crawl results —
// knowing the surface exists is recon intelligence, and the operator's
// OutOfScope list suppresses that — but the crawler must never drive the
// browser there. False positives (a contact form about "delete requests")
// are the deliberate safe direction.
func dangerousURL(u *url.URL) bool {
	return dangerText(u.Path + "?" + u.RawQuery)
}

// safeAriaRoles are the only ARIA roles the interaction engine will click.
// Deliberately excludes state-mutating widgets (switch, checkbox, radio,
// menuitemcheckbox, combobox, slider) — toggling them changes server-side
// state and is out of the "safe menu/tab" contract.
var safeAriaRoles = map[string]struct{}{
	"tab":      {},
	"menuitem": {},
	"button":   {},
	"link":     {},
	"treeitem": {},
	"listitem": {},
	"option":   {},
	"tabpanel": {},
}

// classKeywords are token-ish markers for tab/menu UI in apps that do not
// use ARIA roles. Word boundaries are enforced ("tab" must not match
// "table" or "tabs-panel", keep the false-positive direction conservative).
var classKeyword = regexp.MustCompile(`\b(tab|menu-item|menuitem|nav-item|nav-link)\b`)

// safeClickIntent reports whether (tag, role, class/id token, href nature)
// describes a bounded, deterministic, safe interaction. Eligible:
//   - summary (collapsible sections, pure CSS disclosure),
//   - elements with a safe ARIA role,
//   - elements whose class/id token says tab/menu/nav item,
//   - <a> whose resolved target is the SAME page URL assuming only a
//     fragment change (hash routes such as #/settings).
//
// Everything else is left untouched. Elements inside a form are never
// eligible — even a button inside a form can submit it.
func safeClickIntent(tag, role, tokenHint string, hrefSamePage bool) bool {
	if role != "" {
		if _, ok := safeAriaRoles[role]; ok {
			return true
		}
	}
	if tag == "summary" || tag == "a" && hrefSamePage {
		return true
	}
	return classKeyword.MatchString(tokenHint)
}
