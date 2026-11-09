package extract

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"golang.org/x/net/html"
)

// HTMLFormExtractor fetches HTML pages from the crawl records and parses
// <form action method> with their named inputs into candidates.
type HTMLFormExtractor struct{}

func (HTMLFormExtractor) Name() string { return SourceForm }

func (e HTMLFormExtractor) Extract(ctx context.Context, client *http.Client, req Request, emit func(Candidate) error) error {
	seen := map[string]bool{}
	for _, r := range req.Records {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Prefer forms already parsed by katana. Besides avoiding a duplicate
		// request, this preserves browser-rendered form observations.
		if len(r.Forms) > 0 {
			seen[r.URL] = true
			for _, form := range r.Forms {
				if cand, ok := candidateFromCrawlForm(form, r.URL); ok {
					if err := emit(cand); err != nil {
						return err
					}
				}
			}
		}
		if r.URL == "" || (r.StatusCode != 0 && r.StatusCode >= 400) || isStaticAsset(r.URL) || isJSAsset(r.URL) || seen[r.URL] {
			continue
		}
		seen[r.URL] = true
		body, ctype, ok := fetch(ctx, client, r.URL)
		if !ok || (ctype != "" && !strings.Contains(ctype, "html")) {
			continue
		}
		for _, cand := range mineForms(string(body), r.URL) {
			if err := emit(cand); err != nil {
				return err
			}
		}
	}
	return ctx.Err()
}

// mineForms parses <form> elements (action/method/named inputs) with an HTML
// tokenizer; unclosed forms still count.
func mineForms(page, pageURL string) []Candidate {
	var out []Candidate
	base, err := url.Parse(pageURL)
	if err != nil || base.Host == "" {
		return nil
	}
	var cur *formState
	z := html.NewTokenizer(strings.NewReader(page))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			break
		}
		switch tt {
		case html.StartTagToken, html.SelfClosingTagToken:
			tn, hasAttr := z.TagName()
			switch string(tn) {
			case "form":
				if tt != html.StartTagToken {
					break
				}
				fs := &formState{method: "get"}
				for hasAttr {
					var k, v []byte
					k, v, hasAttr = z.TagAttr()
					switch strings.ToLower(string(k)) {
					case "action":
						fs.action = string(v)
					case "method":
						fs.method = string(v)
					}
				}
				cur = fs
			case "input", "select", "textarea":
				if cur == nil {
					break
				}
				var pname, ptype string
				for hasAttr {
					var k, v []byte
					k, v, hasAttr = z.TagAttr()
					switch strings.ToLower(string(k)) {
					case "name":
						pname = string(v)
					case "type":
						ptype = string(v)
					}
				}
				if pname != "" {
					cur.params = append(cur.params, Param{Name: pname, In: "query", Type: ptype})
				}
			}
		case html.EndTagToken:
			tn, _ := z.TagName()
			if string(tn) == "form" && cur != nil {
				if cand, ok := cur.candidate(base); ok {
					out = append(out, cand)
				}
				cur = nil
			}
		}
	}
	if cur != nil {
		if cand, ok := cur.candidate(base); ok {
			out = append(out, cand)
		}
	}
	return out
}

func candidateFromCrawlForm(form Form, pageURL string) (Candidate, bool) {
	base, err := url.Parse(pageURL)
	if err != nil || base.Host == "" {
		return Candidate{}, false
	}
	state := &formState{action: form.Action, method: form.Method}
	if state.action == "" {
		state.action = pageURL
	}
	for _, name := range form.Parameters {
		if name != "" {
			state.params = append(state.params, Param{Name: name})
		}
	}
	candidate, ok := state.candidate(base)
	if ok && form.Enctype != "" {
		candidate.ContentType = form.Enctype
	}
	return candidate, ok
}

type formState struct {
	action string
	method string
	params []Param
}

func (f *formState) candidate(base *url.URL) (Candidate, bool) {
	method := strings.ToUpper(strings.TrimSpace(f.method))
	if !isHTTPMethod(method) {
		method = http.MethodGet
	}
	action := strings.TrimSpace(f.action)
	if action == "" {
		return Candidate{}, false
	}
	var u string
	if strings.Contains(action, "://") {
		u = action
	} else if ref, err := url.Parse(action); err == nil {
		u = base.ResolveReference(ref).String()
	}
	if u == "" {
		return Candidate{}, false
	}
	in := "query"
	if method != http.MethodGet {
		in = "body"
	}
	params := make([]Param, len(f.params))
	for i, p := range f.params {
		p.In = in
		params[i] = p
	}
	return Candidate{
		Method:      method,
		URL:         u,
		Params:      params,
		ContentType: "application/x-www-form-urlencoded",
		Source:      SourceForm,
		Confidence:  ConfidenceCandidate,
		From:        base.String(),
	}, true
}
