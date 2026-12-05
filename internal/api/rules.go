package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/xyuxu/xlens/internal/core/fingerprint"
	"github.com/xyuxu/xlens/internal/scanner/model"
	"github.com/xyuxu/xlens/internal/scanner/policy"
	"github.com/xyuxu/xlens/internal/service/contract"
	"github.com/xyuxu/xlens/internal/service/rules"
	"github.com/xyuxu/xlens/internal/service/scan"
)

// ---------------------------------------------------------------------------
// 规则库：Nuclei 索引、受管模板 CRUD/启停/导出/单模板 DryRun。
// 外部 template_dirs 永远只读；所有写操作都落在 VulnTemplateRoot 或其 data
// 同级 disabled/dry-run 目录。
// ---------------------------------------------------------------------------

type nucleiTemplate struct {
	Path        string   `json:"path"`
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Severity    string   `json:"severity"`
	Tags        []string `json:"tags,omitempty"`
	Description string   `json:"description,omitempty"`
	Managed     bool     `json:"managed"`
	Enabled     bool     `json:"enabled"`
	// Origin splits the managed root into the two UI collections:
	// "community" is the official nuclei-templates archive, "custom" is a
	// root-level curated file or a user template under custom/.
	Origin string `json:"origin"`
}

// normalizeTemplateID keeps the seed namespace while dropping the historical
// xray marker, so existing deployments render clean IDs without a migration.
func normalizeTemplateID(id string) string {
	return strings.ReplaceAll(strings.TrimSpace(id), "xlens-seed-xray-", "xlens-seed-")
}

// normalizeTemplateName drops the legacy "[xray 移植] " display prefix.
func normalizeTemplateName(name string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(name), "[xray 移植]"))
}

// templateOrigin classifies an indexed file by where it lives under the
// managed root. Official syncs keep the archive layout; root-level curated
// files and user-created templates under custom/ are marked custom.
func templateOrigin(path, managedRoot, disabledRoot string, forceManaged bool) string {
	base := ""
	if managedRoot != "" && rules.PathWithin(managedRoot, path) {
		base = managedRoot
	} else if forceManaged && disabledRoot != "" {
		base = disabledRoot
	}
	if base == "" {
		return "community"
	}
	rel, err := filepath.Rel(filepath.Clean(base), filepath.Clean(path))
	if err != nil {
		return "community"
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	if len(parts) == 1 || parts[0] == "custom" {
		return "custom"
	}
	return "community"
}

var templateCache struct {
	mu      sync.Mutex
	built   time.Time
	key     string
	items   []nucleiTemplate
	loadErr error
}

func (r *Router) templateStore() *rules.TemplateStore {
	return rules.NewTemplateStore(r.svc.VulnTemplateRoot)
}

func (r *Router) templateReadRoots() []string {
	_, roots := r.svc.VulnRuntime()
	if disabled := r.templateStore().DisabledRoot(); disabled != "" {
		roots = append(roots, disabled)
	}
	return roots
}

func (r *Router) refreshNucleiRuntime() ([]nucleiTemplate, error) {
	// Add the managed root before rebuilding: on a template-less boot the newly
	// created file would otherwise be absent from this first index pass.
	r.svc.EnsureVulnTemplateDir(r.svc.VulnTemplateRoot)
	items, err := r.loadNucleiTemplates(true)
	active := 0
	for _, item := range items {
		if item.Enabled {
			active++
		}
	}
	r.svc.SetVulnConfigured(active > 0)
	return items, err
}

// loadNucleiTemplates scans configured roots once and caches the parsed index.
// Disabled managed files are indexed separately so the UI can restore them;
// their data sibling directory is never passed to the scanner.
func (r *Router) loadNucleiTemplates(refresh bool) ([]nucleiTemplate, error) {
	_, dirs := r.svc.VulnRuntime()
	managedRoot := r.svc.VulnTemplateRoot
	disabledRoot := r.templateStore().DisabledRoot()
	key := strings.Join(dirs, "|") + "|managed=" + managedRoot
	templateCache.mu.Lock()
	defer templateCache.mu.Unlock()
	if !refresh && templateCache.key == key && time.Since(templateCache.built) < 10*time.Minute {
		return templateCache.items, templateCache.loadErr
	}
	out := make([]nucleiTemplate, 0)
	var firstErr error
	scanRoot := func(root string, enabled, forceManaged bool) {
		if root == "" {
			return
		}
		root = filepath.Clean(root)
		_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				if firstErr == nil && !errors.Is(err, os.ErrNotExist) {
					firstErr = err
				}
				return nil //nolint:nilerr // best-effort index; unreadable entries are skipped
			}
			if d.IsDir() {
				return nil
			}
			// Do not index symlink aliases; source/download performs a second,
			// strict resolved-path check before opening any file.
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(path))
			if ext != ".yaml" && ext != ".yml" {
				return nil
			}
			if info, statErr := d.Info(); statErr != nil || info.Size() > rules.MaxNucleiTemplateBytes {
				return nil
			}
			raw, readErr := os.ReadFile(path) // #nosec G304 -- operator-configured template root
			if readErr != nil {
				if firstErr == nil {
					firstErr = readErr
				}
				return nil
			}
			meta, parseErr := rules.ParseNucleiTemplate(raw)
			if parseErr != nil {
				return nil
			}
			out = append(out, nucleiTemplate{
				Path: path, ID: normalizeTemplateID(meta.ID), Name: normalizeTemplateName(meta.Name),
				Severity: meta.Severity, Description: meta.Description, Tags: meta.Tags, Enabled: enabled,
				Managed: forceManaged || rules.PathWithin(managedRoot, path),
				Origin:  templateOrigin(path, managedRoot, disabledRoot, forceManaged),
			})
			return nil
		})
	}
	for _, dir := range dirs {
		scanRoot(dir, true, false)
	}
	scanRoot(disabledRoot, false, true)
	sort.Slice(out, func(i, j int) bool {
		if out[i].ID == out[j].ID {
			return out[i].Path < out[j].Path
		}
		return out[i].ID < out[j].ID
	})
	templateCache.key = key
	templateCache.built = time.Now()
	templateCache.items = out
	templateCache.loadErr = firstErr
	return out, firstErr
}

func pageBounds(total, offset, limit, defaultLimit, maxLimit int) (int, int, int) {
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return offset, end, limit
}

func (r *Router) listNucleiTemplates(c *gin.Context) {
	items, err := r.loadNucleiTemplates(c.Query("refresh") == "1")
	if err != nil && len(items) == 0 {
		response(c, nil, err, http.StatusOK)
		return
	}
	search := strings.ToLower(strings.TrimSpace(c.Query("search")))
	severity := strings.ToLower(strings.TrimSpace(c.Query("severity")))
	tag := strings.ToLower(strings.TrimSpace(c.Query("tag")))
	scope := strings.ToLower(strings.TrimSpace(c.Query("scope")))
	includeDisabled := c.Query("include_disabled") == "1" || scope == "custom"
	filtered := make([]nucleiTemplate, 0, len(items))
	for _, t := range items {
		if !includeDisabled && !t.Enabled {
			continue
		}
		if scope == "custom" && t.Origin != "custom" {
			continue
		}
		if scope == "community" && t.Origin != "community" {
			continue
		}
		if c.Query("managed") == "1" && !t.Managed {
			continue
		}
		if c.Query("managed") == "0" && t.Managed {
			continue
		}
		if enabled := c.Query("enabled"); enabled == "1" && !t.Enabled || enabled == "0" && t.Enabled {
			continue
		}
		if severity != "" && t.Severity != severity {
			continue
		}
		if tag != "" {
			found := false
			for _, tg := range t.Tags {
				if strings.EqualFold(tg, tag) {
					found = true
					break
				}
			}
			if !found {
				continue
			}
		}
		if search != "" {
			hay := strings.ToLower(t.ID + " " + t.Name + " " + t.Description)
			if !strings.Contains(hay, search) {
				continue
			}
		}
		filtered = append(filtered, t)
	}
	total := len(filtered)
	offset := intQuery(c, "offset", 0)
	limit := intQuery(c, "limit", 50)
	start, end, limit := pageBounds(total, offset, limit, 50, 200)
	c.JSON(http.StatusOK, gin.H{"items": filtered[start:end], "total": total, "offset": start, "limit": limit})
}

func (r *Router) nucleiTemplateStats(c *gin.Context) {
	items, _ := r.loadNucleiTemplates(false)
	bySeverity := map[string]int{}
	active, managed, disabled, custom, community := 0, 0, 0, 0, 0
	for _, t := range items {
		if t.Managed {
			managed++
		}
		if t.Origin == "custom" {
			custom++
		} else {
			community++
		}
		if !t.Enabled {
			disabled++
			continue
		}
		active++
		bySeverity[t.Severity]++
	}
	_, templateDirs := r.svc.VulnRuntime()
	c.JSON(http.StatusOK, gin.H{
		"total": active, "dirs": templateDirs, "by_severity": bySeverity,
		"managed": managed, "disabled": disabled, "custom": custom, "community": community,
	})
}

// ruleMutationError maps filesystem/rule errors without leaking arbitrary path
// failures as a misleading HTTP 500.
func ruleMutationError(c *gin.Context, err error) {
	switch {
	case err == nil:
		return
	case errors.Is(err, os.ErrNotExist):
		c.JSON(http.StatusNotFound, gin.H{"error": "rule file not found"})
	case errors.Is(err, rules.ErrRuleReadOnly):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, rules.ErrRulePath):
		c.JSON(http.StatusForbidden, gin.H{"error": err.Error()})
	case errors.Is(err, rules.ErrRuleConflict):
		c.JSON(http.StatusConflict, gin.H{"error": err.Error()})
	case contract.IsValidation(err):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	default:
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error()})
	}
}

// nucleiTemplateSource returns complete YAML (never slices editable files).
func (r *Router) nucleiTemplateSource(c *gin.Context) {
	path := strings.TrimSpace(c.Query("path"))
	if path == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path is required"})
		return
	}
	raw, _, err := rules.ReadTemplateFile(r.templateReadRoots(), path)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"path": path, "source": string(raw),
		"managed": rules.PathWithin(r.svc.VulnTemplateRoot, path) || rules.PathWithin(r.templateStore().DisabledRoot(), path),
		"enabled": !rules.PathWithin(r.templateStore().DisabledRoot(), path),
	})
}

func (r *Router) createNucleiTemplate(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
	var req struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	}
	if !bind(c, &req) {
		return
	}
	path, meta, err := r.templateStore().Create(req.Path, []byte(req.Source))
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	r.refreshNucleiRuntime()
	c.JSON(http.StatusCreated, gin.H{
		"path": path, "id": meta.ID, "name": meta.Name, "severity": meta.Severity,
		"tags": meta.Tags, "description": meta.Description, "managed": true, "enabled": true,
	})
}

func (r *Router) updateNucleiTemplate(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<20)
	var req struct {
		Path   string `json:"path"`
		Source string `json:"source"`
	}
	if !bind(c, &req) {
		return
	}
	meta, err := r.templateStore().Update(req.Path, []byte(req.Source))
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	r.refreshNucleiRuntime()
	c.JSON(http.StatusOK, gin.H{"path": req.Path, "id": meta.ID, "name": meta.Name, "saved": true})
}

func (r *Router) deleteNucleiTemplate(c *gin.Context) {
	if err := r.templateStore().Delete(c.Query("path")); err != nil {
		ruleMutationError(c, err)
		return
	}
	r.refreshNucleiRuntime()
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

func (r *Router) setNucleiTemplateEnabled(c *gin.Context) {
	var req struct {
		Path    string `json:"path"`
		Enabled bool   `json:"enabled"`
	}
	if !bind(c, &req) {
		return
	}
	path, err := r.templateStore().SetEnabled(req.Path, req.Enabled)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	r.refreshNucleiRuntime()
	c.JSON(http.StatusOK, gin.H{"path": path, "enabled": req.Enabled})
}

func templateFilename(path string) string {
	name := filepath.Base(path)
	if name == "." || name == string(os.PathSeparator) || name == "" {
		return "template.yaml"
	}
	return name
}

func (r *Router) downloadNucleiTemplate(c *gin.Context) {
	path := strings.TrimSpace(c.Query("path"))
	if path == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "path is required"})
		return
	}
	raw, _, err := rules.ReadTemplateFile(r.templateReadRoots(), path)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": templateFilename(path)}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", raw)
}

func (r *Router) exportNucleiTemplates(c *gin.Context) {
	var req struct {
		Paths []string `json:"paths"`
	}
	if !bind(c, &req) {
		return
	}
	if len(req.Paths) == 0 || len(req.Paths) > 200 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "paths must contain between 1 and 200 templates"})
		return
	}
	type entry struct {
		name string
		data []byte
	}
	entries := make([]entry, 0, len(req.Paths))
	seen := map[string]bool{}
	totalSize := 0
	for _, path := range req.Paths {
		raw, root, err := rules.ReadTemplateFile(r.templateReadRoots(), path)
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		totalSize += len(raw)
		if totalSize > 32<<20 {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "selected templates exceed the 32MB export limit"})
			return
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		name := filepath.ToSlash(rel)
		if rules.PathWithin(r.templateStore().DisabledRoot(), path) {
			name = "disabled/" + name
		}
		if seen[name] {
			name = fmt.Sprintf("%d-%s", len(entries)+1, name)
		}
		seen[name] = true
		entries = append(entries, entry{name: name, data: raw})
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, entry := range entries {
		w, err := zw.Create(entry.name)
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		if _, err := w.Write(entry.data); err != nil {
			ruleMutationError(c, err)
			return
		}
	}
	if err := zw.Close(); err != nil {
		ruleMutationError(c, err)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="xlens-nuclei-templates.zip"`)
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "application/zip", buf.Bytes())
}

// dryRunNucleiTemplate creates the existing vulnerability_scan pipeline with a
// server-generated one-template directory in capability.vuln.template_dirs.
// No request-controlled filesystem path is ever placed into the override.
func (r *Router) dryRunNucleiTemplate(c *gin.Context) {
	if r.svc.Scans == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "scan service not configured"})
		return
	}
	var req struct {
		ProjectID string `json:"project_id"`
		Target    string `json:"target"`
		Path      string `json:"path"`
	}
	if !bind(c, &req) {
		return
	}
	req.ProjectID = strings.TrimSpace(req.ProjectID)
	req.Target = strings.TrimSpace(req.Target)
	if req.ProjectID == "" || req.Target == "" || req.Path == "" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "project_id, target and path are required"})
		return
	}
	preview := r.svc.Scans.ParseTargets([]string{req.Target})
	if preview.Count != 1 || len(preview.Targets) != 1 {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "target must be exactly one valid target"})
		return
	}
	switch preview.Targets[0].Type {
	case model.TargetCIDR, model.TargetIPRange, model.TargetASN:
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "DryRun accepts one domain, IP or URL target, not an expansive target"})
		return
	}
	if rules.PathWithin(r.templateStore().DisabledRoot(), req.Path) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "disabled templates cannot be dry-run; enable the template first"})
		return
	}
	_, vulnTemplateDirs := r.svc.VulnRuntime()
	raw, _, err := rules.ReadTemplateFile(vulnTemplateDirs, req.Path)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	meta, err := rules.ValidateNucleiTemplate(raw)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	stagedDir, err := r.templateStore().StageDryRun(raw)
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	created := false
	defer func() {
		if !created {
			_ = os.RemoveAll(stagedDir) // only the server-created unique directory
		}
	}()
	override, err := json.Marshal(policy.ScanPolicy{Capability: policy.CapabilityOptions{
		Vuln: policy.VulnOptions{TemplateDirs: []string{stagedDir}},
	}})
	if err != nil {
		ruleMutationError(c, err)
		return
	}
	res, err := r.svc.Scans.Create(c.Request.Context(), scan.CreateScanRequest{
		ProjectID: req.ProjectID,
		Name:      "DryRun: " + meta.ID,
		Targets:   []string{req.Target},
		Pipeline:  "vulnerability_scan",
		Preset:    "normal",
		Override:  override,
		Confirm:   true,
	})
	if err != nil {
		response(c, res, err, http.StatusCreated)
		return
	}
	created = true
	c.JSON(http.StatusCreated, gin.H{"scan_id": res.Scan.ID, "scan": res.Scan, "template_id": meta.ID})
}

// ---------------------------------------------------------------------------
// 字典（固定三类，PostgreSQL 词条制）：卡片 / 词条分页 / 词条增删 /
// TXT 追加导入 / 导出 / 重置为种子。子域名爆破与 Web 目录 fuzz 的扫描消费
// 只读数据库词条（经 DictionaryService 注入），不存在文件覆盖语义。
// ---------------------------------------------------------------------------

func (r *Router) dictionariesReady(c *gin.Context) bool {
	if r.svc.Dictionaries == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "dictionary store not configured"})
		return false
	}
	return true
}

func (r *Router) listDictionaries(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	cards, err := r.svc.Dictionaries.List(c.Request.Context())
	response(c, gin.H{"items": cards}, err, http.StatusOK)
}

func (r *Router) listDictionaryEntries(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	offset, ok := boundedIntQuery(c, "offset", 0, 0, 0)
	if !ok {
		return
	}
	limit, ok := boundedIntQuery(c, "limit", 100, 1, 1000)
	if !ok {
		return
	}
	page, err := r.svc.Dictionaries.Entries(c.Request.Context(),
		c.Query("name"), c.Query("kind"), strings.TrimSpace(c.Query("search")), offset, limit)
	response(c, page, err, http.StatusOK)
}

func (r *Router) appendDictionaryEntries(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	var req struct {
		Name   string   `json:"name"`
		Kind   string   `json:"kind"`
		Values []string `json:"values"`
	}
	if !bind(c, &req) {
		return
	}
	added, skipped, err := r.svc.Dictionaries.Append(c.Request.Context(), req.Name, req.Kind, req.Values)
	response(c, gin.H{"added": added, "skipped": skipped}, err, http.StatusOK)
}

func (r *Router) deleteDictionaryEntries(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	name := c.Query("name")
	rawIDs := strings.Split(strings.TrimSpace(c.Query("ids")), ",")
	ids := make([]int64, 0, len(rawIDs))
	for _, raw := range rawIDs {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "ids must be a comma-separated list of positive integers"})
			return
		}
		ids = append(ids, id)
	}
	deleted, err := r.svc.Dictionaries.Delete(c.Request.Context(), name, ids)
	response(c, gin.H{"deleted": deleted}, err, http.StatusOK)
}

func (r *Router) importDictionary(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	name := c.PostForm("name")
	if name == "" {
		name = c.Query("name")
	}
	kind := c.PostForm("kind")
	if kind == "" {
		kind = c.Query("kind")
	}
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "multipart field 'file' is required"})
		return
	}
	if fh.Size > rules.MaxDictionaryBytes {
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "dictionary exceeds the 4MB limit"})
		return
	}
	if ext := strings.ToLower(filepath.Ext(fh.Filename)); ext != ".txt" {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "only .txt imports are supported"})
		return
	}
	src, err := fh.Open()
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	defer func() { _ = src.Close() }()
	data, err := io.ReadAll(io.LimitReader(src, rules.MaxDictionaryBytes+1))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	added, skipped, err := r.svc.Dictionaries.ImportAppend(c.Request.Context(), name, kind, data)
	response(c, gin.H{"added": added, "skipped": skipped}, err, http.StatusOK)
}

func (r *Router) exportDictionary(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	name := c.Query("name")
	lines, err := r.svc.Dictionaries.Export(c.Request.Context(), name, c.Query("kind"))
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	// The credential halves export with a distinguishing filename (the kind
	// is validated by Export); wordlists export under the dictionary name.
	filename := name
	if def, ok := rules.DictionaryDefByName(name); ok && def.Family == rules.DictionaryFamilyCredential {
		filename = name + "-" + strings.ToLower(strings.TrimSpace(c.Query("kind")))
	}
	var buf bytes.Buffer
	for _, line := range lines {
		buf.WriteString(line)
		buf.WriteByte('\n')
	}
	c.Header("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename + ".txt"}))
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(http.StatusOK, "text/plain; charset=utf-8", buf.Bytes())
}

func (r *Router) resetDictionary(c *gin.Context) {
	if !r.dictionariesReady(c) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !bind(c, &req) {
		return
	}
	entries, err := r.svc.Dictionaries.Reset(c.Request.Context(), req.Name)
	response(c, gin.H{"entries": entries}, err, http.StatusOK)
}

// ---------------------------------------------------------------------------
// 模板上传管理：官方 release zip / 单个 YAML → <data>/rules/nuclei。
// ---------------------------------------------------------------------------

func (r *Router) uploadNucleiTemplates(c *gin.Context) {
	root := r.svc.VulnTemplateRoot
	if root == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "template root is not configured"})
		return
	}
	fh, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "multipart field 'file' is required"})
		return
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	extracted := 0
	switch ext {
	case ".zip":
		if fh.Size > 128<<20 {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "zip exceeds the 128MB limit"})
			return
		}
		src, err := fh.Open()
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		defer func() { _ = src.Close() }()
		zr, err := zip.NewReader(src, fh.Size)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "not a valid zip archive"})
			return
		}
		extracted, err = extractZipTemplates(zr, root)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	case ".yaml", ".yml":
		if fh.Size > rules.MaxNucleiTemplateBytes {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"error": "a single template must be <= 16MB"})
			return
		}
		src, err := fh.Open()
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		defer func() { _ = src.Close() }()
		data, err := io.ReadAll(io.LimitReader(src, rules.MaxNucleiTemplateBytes+1))
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		rel := filepath.Join("custom", filepath.Base(fh.Filename))
		_, _, err = r.templateStore().Create(rel, data)
		if errors.Is(err, rules.ErrRuleConflict) {
			_, err = r.templateStore().Update(filepath.Join(root, rel), data)
		}
		if err != nil {
			ruleMutationError(c, err)
			return
		}
		extracted = 1
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "only .zip, .yaml, .yml uploads are supported"})
		return
	}

	items, _ := r.refreshNucleiRuntime()
	active := 0
	for _, item := range items {
		if item.Enabled {
			active++
		}
	}
	_, templateDirs := r.svc.VulnRuntime()
	c.JSON(http.StatusOK, gin.H{"extracted": extracted, "total": active, "dirs": templateDirs})
}

// extractZipTemplates writes only YAML entries, defending against zip-slip,
// absolute paths, symlink parents, oversized entries and file-count bombs.
func extractZipTemplates(zr *zip.Reader, root string) (int, error) {
	if len(zr.File) > 30000 {
		return 0, fmt.Errorf("archive contains too many files (%d > 30000)", len(zr.File))
	}
	extracted := 0
	totalUncompressed := uint64(0)
	store := rules.NewTemplateStore(root)
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		name := filepath.ToSlash(f.Name)
		// GitHub archives wrap every entry in nuclei-templates-<ref>/. Store
		// templates directly under the unified root instead of adding another
		// nesting level on every sync.
		parts := strings.Split(name, "/")
		if len(parts) > 1 && strings.HasPrefix(parts[0], "nuclei-templates") {
			name = strings.Join(parts[1:], "/")
		}
		if name == "" {
			continue
		}
		if strings.HasPrefix(name, "/") || strings.Contains(name, ":") || strings.Contains(name, `\`) {
			return extracted, fmt.Errorf("%w: unsafe entry path %s", rules.ErrRulePath, f.Name)
		}
		unsafe := false
		for _, part := range strings.Split(name, "/") {
			if part == ".." || part == "" {
				unsafe = true
				break
			}
		}
		if unsafe {
			return extracted, fmt.Errorf("%w: unsafe entry path %s", rules.ErrRulePath, f.Name)
		}
		ext := strings.ToLower(filepath.Ext(name))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}
		if f.UncompressedSize64 > rules.MaxNucleiTemplateBytes {
			continue // skip oversized entries rather than failing the batch
		}
		rc, err := f.Open()
		if err != nil {
			return extracted, err
		}
		data, err := io.ReadAll(io.LimitReader(rc, rules.MaxNucleiTemplateBytes+1))
		_ = rc.Close()
		if err != nil {
			return extracted, err
		}
		if len(data) > rules.MaxNucleiTemplateBytes {
			continue
		}
		totalUncompressed += uint64(len(data))
		if totalUncompressed > 256<<20 {
			return extracted, fmt.Errorf("archive expands beyond the 256MB template limit")
		}
		// Community archives contain non-template YAML too (.github workflows,
		// profiles, helper configs). Parse before import and skip them instead
		// of aborting the whole sync on the first non-template file. Parse (not
		// full Validate) keeps id-only intranet templates importable.
		if _, err := rules.ParseNucleiTemplate(data); err != nil {
			continue
		}
		if _, err := store.Import(filepath.FromSlash(name), data); err != nil {
			return extracted, err
		}
		extracted++
	}
	if extracted == 0 {
		return 0, fmt.Errorf("archive contains no valid .yaml/.yml templates")
	}
	return extracted, nil
}

// ---------------------------------------------------------------------------
// 指纹库 ARL 对齐: CRUD + 批量删除 + 导入导出。
// ---------------------------------------------------------------------------

func (r *Router) fingerprintReady(c *gin.Context) bool {
	if r.svc.Fingerprints == nil {
		c.JSON(http.StatusNotImplemented, gin.H{"error": "fingerprint store not configured"})
		return false
	}
	return true
}

func (r *Router) listFingerprints(c *gin.Context) {
	if !r.fingerprintReady(c) {
		return
	}
	rules, err := r.svc.Fingerprints.List(c.Request.Context())
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	keyword := strings.ToLower(strings.TrimSpace(c.Query("q")))
	filtered := rules
	if keyword != "" {
		filtered = make([]fingerprint.Rule, 0, len(rules))
		for _, rule := range rules {
			if strings.Contains(strings.ToLower(rule.Name+" "+rule.Pattern), keyword) {
				filtered = append(filtered, rule)
			}
		}
	}
	total := len(filtered)
	offset := intQuery(c, "offset", 0)
	limit := intQuery(c, "limit", 50)
	start, end, limit := pageBounds(total, offset, limit, 50, 500)
	response(c, gin.H{"items": filtered[start:end], "total": total, "offset": start, "limit": limit}, nil, http.StatusOK)
}

func (r *Router) createFingerprint(c *gin.Context) {
	if !r.fingerprintReady(c) {
		return
	}
	var rule fingerprint.Rule
	if !bind(c, &rule) {
		return
	}
	rule.ID = ""
	if err := r.svc.Fingerprints.Create(c.Request.Context(), &rule); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	response(c, rule, nil, http.StatusCreated)
}

func (r *Router) updateFingerprint(c *gin.Context) {
	if !r.fingerprintReady(c) {
		return
	}
	var rule fingerprint.Rule
	if !bind(c, &rule) {
		return
	}
	rule.ID = c.Param("id")
	if err := r.svc.Fingerprints.Update(c.Request.Context(), &rule); err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	response(c, rule, nil, http.StatusOK)
}

func (r *Router) deleteFingerprints(c *gin.Context) {
	if !r.fingerprintReady(c) {
		return
	}
	var req struct {
		IDs []string `json:"ids"`
	}
	if !bind(c, &req) {
		return
	}
	n, err := r.svc.Fingerprints.Delete(c.Request.Context(), req.IDs)
	response(c, gin.H{"deleted": n}, err, http.StatusOK)
}

func (r *Router) importFingerprints(c *gin.Context) {
	if !r.fingerprintReady(c) {
		return
	}
	var req struct {
		Rules []fingerprint.Rule `json:"rules"`
	}
	if !bind(c, &req) {
		return
	}
	n, err := r.svc.Fingerprints.Import(c.Request.Context(), req.Rules)
	response(c, gin.H{"imported": n, "total": len(req.Rules)}, err, http.StatusOK)
}

func (r *Router) exportFingerprints(c *gin.Context) {
	if !r.fingerprintReady(c) {
		return
	}
	rules, err := r.svc.Fingerprints.List(c.Request.Context())
	if err != nil {
		response(c, nil, err, http.StatusOK)
		return
	}
	c.Header("Content-Disposition", `attachment; filename="xlens-fingerprints.json"`)
	c.JSON(http.StatusOK, gin.H{"rules": rules})
}
