package service

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// PoCPlugin is the editable Python plugin metadata read from its source.
type PoCPlugin struct {
	PluginName string    `json:"plugin_name"`
	VulName    string    `json:"vul_name"`
	AppName    string    `json:"app_name"`
	Severity   string    `json:"severity"`
	Scheme     string    `json:"scheme"`
	PluginType string    `json:"plugin_type"`
	Size       int64     `json:"size"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type PoCStore struct{ root string }

func NewPoCStore(dataDir string) *PoCStore {
	return &PoCStore{root: filepath.Join(dataDir, "poc-plugins")}
}

var (
	pocNamePattern   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_]{0,127}$`)
	pocMetaPattern   = regexp.MustCompile(`(?m)self\.(vul_name|app_name|severity|plugin_type)\s*=\s*["']([^"']*)["']`)
	pocSchemePattern = regexp.MustCompile(`(?m)self\.scheme\s*=\s*\[([^\]]*)\]`)
)

func (s *PoCStore) List(_ context.Context, search string) ([]PoCPlugin, error) {
	entries, err := os.ReadDir(s.root)
	if os.IsNotExist(err) {
		return []PoCPlugin{}, nil
	}
	if err != nil {
		return nil, err
	}
	search = strings.ToLower(strings.TrimSpace(search))
	out := make([]PoCPlugin, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || strings.ToLower(filepath.Ext(entry.Name())) != ".py" {
			continue
		}
		plugin, err := s.readMetadata(entry.Name())
		if err != nil {
			continue
		}
		haystack := strings.ToLower(plugin.PluginName + " " + plugin.VulName + " " + plugin.AppName + " " + plugin.Severity + " " + plugin.PluginType)
		if search != "" && !strings.Contains(haystack, search) {
			continue
		}
		out = append(out, plugin)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

func (s *PoCStore) readMetadata(name string) (PoCPlugin, error) {
	path, err := s.path(name)
	if err != nil {
		return PoCPlugin{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return PoCPlugin{}, err
	}
	source, err := os.ReadFile(path)
	if err != nil {
		return PoCPlugin{}, err
	}
	plugin := PoCPlugin{PluginName: strings.TrimSuffix(name, ".py"), Size: info.Size(), UpdatedAt: info.ModTime().UTC(), PluginType: "poc"}
	for _, match := range pocMetaPattern.FindAllStringSubmatch(string(source), -1) {
		switch match[1] {
		case "vul_name":
			plugin.VulName = match[2]
		case "app_name":
			plugin.AppName = match[2]
		case "severity":
			plugin.Severity = match[2]
		case "plugin_type":
			plugin.PluginType = strings.ToLower(match[2])
		}
	}
	if match := pocSchemePattern.FindStringSubmatch(string(source)); len(match) == 2 {
		plugin.Scheme = strings.Join(strings.Fields(strings.ReplaceAll(match[1], ",", " ")), " ")
	}
	return plugin, nil
}

func (s *PoCStore) Source(name string) (string, error) {
	path, err := s.path(name)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path)
	return string(data), err
}

func (s *PoCStore) Save(name, source string) error {
	if !pocNamePattern.MatchString(strings.TrimSuffix(name, ".py")) {
		return errValidation("invalid Python plugin name")
	}
	if len(source) == 0 || len(source) > 512<<10 {
		return errValidation("Python plugin source must be between 1 byte and 512KB")
	}
	if !strings.Contains(source, "class Plugin(") {
		return errValidation("Python plugin must define class Plugin")
	}
	path, err := s.path(name)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(path, []byte(source), 0o644)
}

func (s *PoCStore) Delete(names []string) (int, error) {
	deleted := 0
	for _, name := range names {
		path, err := s.path(name)
		if err != nil {
			return deleted, err
		}
		if err := os.Remove(path); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return deleted, err
		}
		deleted++
	}
	return deleted, nil
}

func (s *PoCStore) Export(names []string, writer io.Writer) error {
	zw := zip.NewWriter(writer)
	defer func() { _ = zw.Close() }()
	for _, name := range names {
		path, err := s.path(name)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		entry, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := entry.Write(data); err != nil {
			return err
		}
	}
	return nil
}

func (s *PoCStore) path(name string) (string, error) {
	if !pocNamePattern.MatchString(strings.TrimSuffix(name, ".py")) || filepath.Ext(name) != ".py" {
		return "", errValidation("invalid Python plugin filename")
	}
	path := filepath.Join(s.root, name)
	if filepath.Base(path) != name {
		return "", errValidation("invalid Python plugin path")
	}
	return path, nil
}

const DefaultPythonPoCTemplate = `from xing.core.BasePlugin import BasePlugin
from xing.utils import http_req
from xing.core import PluginType, SchemeType

class Plugin(BasePlugin):
    def __init__(self):
        super(Plugin, self).__init__()
        self.plugin_type = PluginType.POC
        self.vul_name = "漏洞名称"
        self.app_name = "应用名称"
        self.severity = "High"
        self.scheme = [SchemeType.HTTPS, SchemeType.HTTP]

    def verify(self, target):
        conn = http_req(target)
        if conn.status_code == 200 and b"keyword" in conn.content:
            return target
`

func (s *PoCStore) String() string { return fmt.Sprintf("Python PoC store: %s", s.root) }
