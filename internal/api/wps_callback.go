package api

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	xlai "github.com/xyuxu/xlens/internal/ai"
	"github.com/xyuxu/xlens/internal/notify"
	"github.com/xyuxu/xlens/internal/scanner/target"
)

// WPS inbound callback: WPS verifies the URL with GET, then POSTs the
// @robot message. We acknowledge immediately (WPS has a short timeout) and
// run the AI chat in the background, replying through the same channel's
// outbound webhook.
type wpsCallbackPayload struct {
	ChatID   int64  `json:"chatid"`
	Creator  int64  `json:"creator"`
	Content  string `json:"content"`
	RobotKey string `json:"robot_key"`
	URL      string `json:"url"`
	CTime    int64  `json:"ctime"`
}

var (
	wpsMentionRE = regexp.MustCompile(`(?is)<at[^>]*>.*?</at>`)
	wpsPunctRE   = strings.NewReplacer("，", " ", "。", " ", "；", " ", "：", " ", ",", " ", "；", " ", "\n", " ")
)

func cleanWPSContent(raw string) string {
	s := wpsMentionRE.ReplaceAllString(raw, " ")
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "@") {
		fields := strings.Fields(s)
		if len(fields) > 1 {
			s = strings.Join(fields[1:], " ")
		}
	}
	return strings.TrimSpace(s)
}

func extractWPSTargets(content string) []string {
	fields := strings.Fields(wpsPunctRE.Replace(content))
	parsed, _ := target.Parse(fields)
	out := make([]string, 0, len(parsed))
	for _, t := range parsed {
		out = append(out, t.Value)
	}
	return out
}

type wpsSeenCache struct {
	mu      sync.Mutex
	entries map[string]time.Time
}

func (c *wpsSeenCache) claim(key string) bool {
	if key == "" {
		return true
	}
	now := time.Now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.entries) > 4096 {
		for k, until := range c.entries {
			if now.After(until) {
				delete(c.entries, k)
			}
		}
	}
	if until, ok := c.entries[key]; ok && now.Before(until) {
		return false
	}
	c.entries[key] = now.Add(10 * time.Minute)
	return true
}

var wpsSeen = &wpsSeenCache{entries: map[string]time.Time{}}

func (r *Router) wpsCallbackVerify(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()
	ch, err := r.svc.Notifications.RawChannel(ctx, c.Param("id"))
	if err != nil || ch.Kind != notify.KindWPS || !ch.Enabled {
		c.JSON(http.StatusNotFound, gin.H{"result": "not found"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": "ok"})
}

func (r *Router) wpsCallback(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	ch, err := r.svc.Notifications.RawChannel(ctx, c.Param("id"))
	if err != nil || ch.Kind != notify.KindWPS || !ch.Enabled {
		c.JSON(http.StatusNotFound, gin.H{"result": "not found"})
		return
	}
	key, _ := ch.Config["key"].(string)
	if strings.TrimSpace(key) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"result": "robot key not configured"})
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var payload wpsCallbackPayload
	if err := c.ShouldBindJSON(&payload); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"result": "bad request"})
		return
	}
	if !secretEqual(payload.RobotKey, key) {
		c.JSON(http.StatusUnauthorized, gin.H{"result": "unauthorized"})
		return
	}
	clean := cleanWPSContent(payload.Content)
	if clean == "" {
		c.JSON(http.StatusOK, gin.H{"result": "ok"})
		return
	}
	// Dedup on channel + robot key + content + the message timestamp.
	// string(rune(CTime)) was wrong: Unix seconds far exceed the Unicode
	// max code point and collapse to U+FFFD, so distinct timestamps were
	// indistinguishable (XL audit finding). Use strconv.FormatInt so the
	// dedup key carries the real timestamp.
	var dedupKey string
	if payload.CTime > 0 {
		dedupKey = strings.Join([]string{ch.ID, payload.RobotKey, clean, strconv.FormatInt(payload.CTime, 10)}, "|")
	} else {
		dedupKey = ch.ID + "|" + payload.RobotKey + "|" + clean
	}
	if !wpsSeen.claim(dedupKey) {
		c.JSON(http.StatusOK, gin.H{"result": "ok"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"result": "ok"})
	r.goBackground("wps command", func(ctx context.Context) {
		r.runWPSCommand(ctx, ch.ID, clean)
	})
}

func (r *Router) runWPSCommand(parent context.Context, channelID, content string) {
	ctx, cancel := context.WithTimeout(parent, 150*time.Second)
	defer cancel()
	ch, err := r.svc.Notifications.RawChannel(ctx, channelID)
	if err != nil {
		return
	}
	reply := func(text string) {
		if r.svc.Notifications == nil || strings.TrimSpace(text) == "" {
			return
		}
		_ = r.svc.Notifications.SendChannel(ctx, ch, notify.Message{
			Event: "wps_command",
			Title: "XLens 指令结果",
			Lines: []string{text},
		})
	}

	projectID := ch.ProjectID
	if projectID == "" {
		targets := extractWPSTargets(content)
		if len(targets) == 0 {
			reply("未识别到有效目标。请发送域名、IP、CIDR 或 URL，例如：扫描 example.com")
			return
		}
		projectID, _, err = r.svc.Projects.EnsureReconProject(ctx, targets)
		if err != nil {
			reply("创建项目失败：" + err.Error())
			return
		}
	}
	if r.ai == nil {
		reply("AI 对话未配置，请在系统设置中启用 AI 模型")
		return
	}
	res, err := r.ai.Chat(ctx, xlai.ChatRequest{ProjectID: projectID, Message: content})
	if err != nil {
		reply("执行失败：" + err.Error())
		return
	}
	answer := strings.TrimSpace(res.Answer)
	if answer == "" {
		answer = "已受理。"
	}
	reply(answer)
}
