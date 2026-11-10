package icp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestNormalizeKeyword(t *testing.T) {
	cases := map[string]string{
		"HTTPS://Example.COM/path?q=1": "example.com",
		"example.com.":                 "example.com",
		"user@example.com":             "example.com",
		"example.com:8443":             "example.com",
		"":                             "",
	}
	for in, want := range cases {
		if got := NormalizeKeyword(in); got != want {
			t.Errorf("NormalizeKeyword(%q) = %q, want %q", in, got, want)
		}
	}
}

func testPNG(t *testing.T, img image.Image) string {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestSolveSliderFindsSquareGap(t *testing.T) {
	const w, h = 300, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// A textured background so the gap color is distinct.
			v := uint8((x*7 + y*13) % 90)
			img.Set(x, y, color.RGBA{R: 40 + v, G: 60 + v, B: 90 + v, A: 255})
		}
	}
	// Gap: 30x30 square around x=170, y=60.
	gap := color.RGBA{R: 245, G: 245, B: 245, A: 255}
	for y := 60; y < 90; y++ {
		for x := 170; x < 200; x++ {
			img.Set(x, y, gap)
		}
	}
	small := image.NewRGBA(image.Rect(0, 0, 60, 60))
	for y := 0; y < 60; y++ {
		for x := 0; x < 60; x++ {
			small.Set(x, y, color.RGBA{R: 20, G: 30, B: 40, A: 255})
		}
	}
	offset, err := SolveSlider(testPNG(t, small), testPNG(t, img))
	if err != nil {
		t.Fatalf("SolveSlider: %v", err)
	}
	if offset != 170 {
		t.Fatalf("offset = %d, want 170", offset)
	}
}

func TestQueryCaptchaFlow(t *testing.T) {
	const w, h = 300, 160
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			v := uint8((x*3 + y*5) % 70)
			img.Set(x, y, color.RGBA{R: 30 + v, G: 50 + v, B: 70 + v, A: 255})
		}
	}
	for y := 40; y < 80; y++ {
		for x := 120; x < 160; x++ {
			img.Set(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
		}
	}
	big := testPNG(t, img)
	small := testPNG(t, image.NewRGBA(image.Rect(0, 0, 80, 80)))

	var sawQuery bool
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		path := r.URL.Path
		switch {
		case strings.HasSuffix(path, "/auth"):
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"success": true,
				"params":  map[string]any{"bussiness": "token-1", "expire": 300000},
			})
		case strings.HasSuffix(path, "/image/getCheckImagePoint"):
			if r.Header.Get("token") != "token-1" {
				t.Errorf("captcha missing token header")
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"success": true,
				"params":  map[string]any{"uuid": "u-1", "bigImage": big, "smallImage": small},
			})
		case strings.HasSuffix(path, "/image/checkImage"):
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["key"] != "u-1" || body["value"] != "120" {
				t.Errorf("checkImage body = %v", body)
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{"success": true, "params": "sign-1"})
		case strings.HasSuffix(path, "/icpAbbreviateInfo/queryByCondition"):
			sawQuery = true
			if r.Header.Get("uuid") != "u-1" || r.Header.Get("sign") != "sign-1" || r.Header.Get("token") != "token-1" {
				t.Errorf("query headers = %v", r.Header)
			}
			_ = json.NewEncoder(rw).Encode(map[string]any{
				"success": true,
				"params": map[string]any{
					"total": 1,
					"list": []map[string]any{{
						"domain": "example.com", "unitName": "Example Ltd",
						"natureName": "企业", "mainLicence": "京ICP备00000000号",
						"serviceLicence": "京ICP备00000000号-1", "updateRecordTime": "2026-01-01",
					}},
				},
			})
		default:
			http.NotFound(rw, r)
		}
	}))
	defer srv.Close()

	c, err := New(Config{BaseURL: srv.URL, Interval: time.Millisecond, CacheTTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Query(context.Background(), "https://example.com/path")
	if err != nil {
		t.Fatalf("Query: %v", err)
	}
	if !sawQuery || res.Query != "example.com" || len(res.Records) != 1 {
		t.Fatalf("unexpected result: %+v", res)
	}
	rec := res.Records[0]
	if rec.UnitName != "Example Ltd" || rec.ServiceLicence != "京ICP备00000000号-1" {
		t.Fatalf("unexpected record: %+v", rec)
	}
	// Second query must be served from cache, not the network.
	res2, err := c.Query(context.Background(), "example.com")
	if err != nil || !res2.Cached {
		t.Fatalf("cache miss: %+v err=%v", res2, err)
	}
}

func TestBlockedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(rw, "已被创宇盾拦截")
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL, Interval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.Query(context.Background(), "example.com")
	if err == nil || !strings.Contains(err.Error(), ErrBlocked.Error()) {
		// Query wraps errors; ErrBlocked must still be visible.
		if err == nil || !isErrBlocked(err) {
			t.Fatalf("want ErrBlocked, got %v", err)
		}
	}
}

func isErrBlocked(err error) bool {
	for err != nil {
		if err == ErrBlocked {
			return true
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestInvalidProxy(t *testing.T) {
	if _, err := New(Config{Proxy: "://bad"}); err == nil {
		t.Fatal("expected invalid proxy error")
	}
}

func TestWAFCooldownStopsRetries(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		hits++
		rw.WriteHeader(http.StatusForbidden)
		_, _ = fmt.Fprint(rw, "当前访问疑似黑客攻击，已被创宇盾拦截")
	}))
	defer srv.Close()
	c, err := New(Config{BaseURL: srv.URL, Interval: time.Millisecond, WAFCooldown: time.Minute, MaxAttempts: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Query(context.Background(), "a.example"); !isErrBlocked(err) {
		t.Fatalf("want ErrBlocked, got %v", err)
	}
	if hits != 1 {
		t.Fatalf("expected one request before cooldown, got %d", hits)
	}
	if cd := c.Cooldown(); cd <= 0 {
		t.Fatalf("expected active cooldown, got %s", cd)
	}
	// A second query must fail fast without touching the network.
	if _, err := c.Query(context.Background(), "b.example"); !isErrBlocked(err) {
		t.Fatalf("want ErrBlocked from cooldown, got %v", err)
	}
	if hits != 1 {
		t.Fatalf("cooldown did not stop requests: hits=%d", hits)
	}
}
