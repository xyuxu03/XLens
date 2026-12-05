package rules

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/xyuxu/xlens/internal/service/contract"
	"gopkg.in/yaml.v3"
)

// MaxNucleiTemplateBytes bounds one parsed/indexed template. The upstream
// WordPress plugin detection template is ~10MB, so a 1MB ceiling silently
// drops valid upstream templates. 16MiB keeps the full catalog readable while
// still bounding per-file memory use.
const MaxNucleiTemplateBytes = 16 << 20

var (
	// ErrRulePath marks path traversal, symlink escapes and non-regular files.
	ErrRulePath = errors.New("unsafe rule path")
	// ErrRuleReadOnly marks writes attempted outside the managed template root.
	ErrRuleReadOnly = errors.New("template is outside the managed template root")
	// ErrRuleConflict prevents create/enable/disable from replacing another file.
	ErrRuleConflict = errors.New("rule destination already exists")
)

// TemplateMetadata is the small, stable subset of a nuclei document used by
// the rule index and the dry-run response.
type TemplateMetadata struct {
	ID          string
	Name        string
	Severity    string
	Tags        []string
	Description string
}

// TemplateStore owns all mutable nuclei files. Operator-supplied external
// template directories deliberately never pass through this store's mutations.
type TemplateStore struct {
	root string
}

// disabledRootName / dryRunRootName are sibling directories of the template
// root where disabled templates are quarantined and dry-run scratch lives.
const (
	disabledRootName = "nuclei-disabled"
	dryRunRootName   = "nuclei-dry-runs"
)

func NewTemplateStore(root string) *TemplateStore {
	if strings.TrimSpace(root) == "" {
		return &TemplateStore{}
	}
	clean := filepath.Clean(root)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	return &TemplateStore{root: clean}
}

func (s *TemplateStore) Root() string { return s.root }

func (s *TemplateStore) DisabledRoot() string {
	if s.root == "" || s.root == "." {
		return ""
	}
	return filepath.Join(filepath.Dir(s.root), disabledRootName)
}

func (s *TemplateStore) DryRunRoot() string {
	if s.root == "" || s.root == "." {
		return ""
	}
	return filepath.Join(filepath.Dir(s.root), dryRunRootName)
}

// PathWithin performs lexical containment only. File operations additionally
// evaluate symlinks and require a regular file; this helper is safe for index
// classification where no filesystem object is opened.
func PathWithin(root, path string) bool {
	if root == "" || path == "" {
		return false
	}
	rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(path))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func absoluteClean(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%w: empty path", ErrRulePath)
	}
	abs, err := filepath.Abs(filepath.Clean(path))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrRulePath, err)
	}
	return abs, nil
}

// rejectSymlinkComponents rejects every symlink below root (the configured
// root itself may be an operator-controlled symlink). EvalSymlinks below also
// verifies the final resolved target remains inside the resolved root.
func rejectSymlinkComponents(root, path string, includeLeaf bool) error {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("%w: outside root", ErrRulePath)
	}
	if rel == "." {
		return nil
	}
	parts := strings.Split(rel, string(os.PathSeparator))
	if !includeLeaf && len(parts) > 0 {
		parts = parts[:len(parts)-1]
	}
	cur := root
	for _, part := range parts {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlink component %s", ErrRulePath, cur)
		}
	}
	return nil
}

// resolveExisting confines an existing regular file to root. Both lexical and
// resolved paths are checked, so "../" and symlink aliases cannot escape it.
func resolveExisting(root, path string) (string, error) {
	absRoot, err := absoluteClean(root)
	if err != nil {
		return "", err
	}
	absPath, err := absoluteClean(path)
	if err != nil {
		return "", err
	}
	if !PathWithin(absRoot, absPath) || absPath == absRoot {
		return "", fmt.Errorf("%w: outside root", ErrRulePath)
	}
	if err := rejectSymlinkComponents(absRoot, absPath, true); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	resolvedPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		return "", err
	}
	if !PathWithin(resolvedRoot, resolvedPath) || resolvedRoot == resolvedPath {
		return "", fmt.Errorf("%w: symlink escape", ErrRulePath)
	}
	info, err := os.Stat(resolvedPath)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%w: not a regular file", ErrRulePath)
	}
	return absPath, nil
}

// makeDestinationDirs checks each existing component before creating its
// child. Unlike MkdirAll on the full destination, a pre-existing symlink below
// root is rejected before any directory can be created through it.
func makeDestinationDirs(root, dir string) error {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("%w: outside root", ErrRulePath)
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, part := range strings.Split(rel, string(os.PathSeparator)) {
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(cur, 0o755); err != nil && !errors.Is(err, fs.ErrExist) {
				return err
			}
			info, err = os.Lstat(cur)
		}
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return fmt.Errorf("%w: non-directory or symlink component %s", ErrRulePath, cur)
		}
	}
	return nil
}

// prepareDestination validates a would-be file and its parents. It creates
// missing directories but never follows a symlink below the managed root.
func prepareDestination(root, path string) (string, error) {
	absRoot, err := absoluteClean(root)
	if err != nil {
		return "", err
	}
	absPath, err := absoluteClean(path)
	if err != nil {
		return "", err
	}
	if !PathWithin(absRoot, absPath) || absPath == absRoot {
		return "", fmt.Errorf("%w: outside root", ErrRulePath)
	}
	if err := makeDestinationDirs(absRoot, filepath.Dir(absPath)); err != nil {
		return "", err
	}
	if err := rejectSymlinkComponents(absRoot, filepath.Dir(absPath), true); err != nil {
		return "", err
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return "", err
	}
	resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(absPath))
	if err != nil {
		return "", err
	}
	if !PathWithin(resolvedRoot, resolvedParent) {
		return "", fmt.Errorf("%w: symlink escape", ErrRulePath)
	}
	if info, err := os.Lstat(absPath); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return "", fmt.Errorf("%w: destination is not a regular file", ErrRulePath)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return absPath, nil
}

// atomicWriteFile writes beside the destination, fsyncs and renames. Readers
// therefore observe either the old complete YAML or the new complete YAML.
func atomicWriteFile(path string, data []byte, perm fs.FileMode) (retErr error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".xlens-write-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() {
		_ = tmp.Close()
		if retErr != nil {
			_ = os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(perm); err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return nil
}

var nucleiIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

// ParseNucleiTemplate reads index metadata. It intentionally accepts any
// protocol supported by nuclei; the stricter save validation is separate.
func ParseNucleiTemplate(data []byte) (TemplateMetadata, error) {
	var doc struct {
		ID   string `yaml:"id"`
		Info struct {
			Name        string `yaml:"name"`
			Severity    string `yaml:"severity"`
			Tags        any    `yaml:"tags"`
			Description string `yaml:"description"`
		} `yaml:"info"`
	}
	if len(data) > MaxNucleiTemplateBytes {
		return TemplateMetadata{}, contract.Invalid("nuclei template exceeds the 16MB limit")
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return TemplateMetadata{}, contract.Invalid("nuclei template must be UTF-8 text without NUL bytes")
	}
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return TemplateMetadata{}, contract.Invalid("invalid nuclei YAML: " + err.Error())
	}
	doc.ID = strings.TrimSpace(doc.ID)
	if doc.ID == "" {
		return TemplateMetadata{}, contract.Invalid("nuclei template id is required")
	}
	meta := TemplateMetadata{
		ID: doc.ID, Name: strings.TrimSpace(doc.Info.Name),
		Severity:    strings.ToLower(strings.TrimSpace(doc.Info.Severity)),
		Description: strings.TrimSpace(doc.Info.Description),
	}
	switch tags := doc.Info.Tags.(type) {
	case string:
		for _, tag := range strings.Split(tags, ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				meta.Tags = append(meta.Tags, tag)
			}
		}
	case []any:
		for _, value := range tags {
			if tag, ok := value.(string); ok && strings.TrimSpace(tag) != "" {
				meta.Tags = append(meta.Tags, strings.TrimSpace(tag))
			}
		}
	}
	return meta, nil
}

// ValidateNucleiTemplate applies the save/upload contract: useful metadata
// plus at least one executable protocol/workflow section. Unknown nuclei keys
// remain untouched because the original YAML bytes are what gets persisted.
func ValidateNucleiTemplate(data []byte) (TemplateMetadata, error) {
	meta, err := ParseNucleiTemplate(data)
	if err != nil {
		return TemplateMetadata{}, err
	}
	if !nucleiIDPattern.MatchString(meta.ID) {
		return TemplateMetadata{}, contract.Invalid("nuclei template id may contain only letters, digits, dot, underscore and dash (max 128)")
	}
	if meta.Name == "" {
		return TemplateMetadata{}, contract.Invalid("nuclei template info.name is required")
	}
	switch meta.Severity {
	case "info", "low", "medium", "high", "critical", "unknown":
	default:
		return TemplateMetadata{}, contract.Invalid("nuclei template info.severity must be info, low, medium, high, critical or unknown")
	}
	var fields map[string]any
	if err := yaml.Unmarshal(data, &fields); err != nil {
		return TemplateMetadata{}, contract.Invalid("invalid nuclei YAML: " + err.Error())
	}
	protocols := []string{"http", "requests", "dns", "network", "tcp", "file", "headless", "javascript", "code", "ssl", "websocket", "whois", "flow", "workflows"}
	for _, key := range protocols {
		if value, ok := fields[key]; ok && value != nil {
			return meta, nil
		}
	}
	return TemplateMetadata{}, contract.Invalid("nuclei template has no executable protocol or workflow section")
}

// ReadTemplateFile securely reads a file from one of the supplied roots.
func ReadTemplateFile(roots []string, path string) ([]byte, string, error) {
	for _, root := range roots {
		if root == "" || !PathWithin(root, path) {
			continue
		}
		resolved, err := resolveExisting(root, path)
		if err != nil {
			return nil, root, err
		}
		info, err := os.Stat(resolved)
		if err != nil {
			return nil, root, err
		}
		if info.Size() > MaxNucleiTemplateBytes {
			return nil, root, contract.Invalid("nuclei template exceeds the 16MB editable limit")
		}
		data, err := os.ReadFile(resolved) // #nosec G304 -- resolveExisting confines this path
		return data, root, err
	}
	return nil, "", fmt.Errorf("%w: outside configured template roots", ErrRulePath)
}

func (s *TemplateStore) managedExisting(path string) (root, resolved string, err error) {
	if s.root == "" || s.root == "." {
		return "", "", contract.Invalid("managed template root is not configured")
	}
	for _, candidate := range []string{s.root, s.DisabledRoot()} {
		if PathWithin(candidate, path) {
			resolved, err = resolveExisting(candidate, path)
			return candidate, resolved, err
		}
	}
	return "", "", ErrRuleReadOnly
}

// ReadManaged returns full, non-truncated source for a managed active/disabled file.
func (s *TemplateStore) ReadManaged(path string) ([]byte, error) {
	_, resolved, err := s.managedExisting(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return nil, err
	}
	if info.Size() > MaxNucleiTemplateBytes {
		return nil, contract.Invalid("nuclei template exceeds the 16MB editable limit")
	}
	return os.ReadFile(resolved) // #nosec G304 -- managedExisting confines this path
}

func cleanTemplateRelative(rel, id string) (string, error) {
	rel = strings.TrimSpace(rel)
	if rel == "" {
		rel = "custom/" + id + ".yaml"
	}
	if strings.Contains(rel, `\`) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("%w: template path must be relative", ErrRulePath)
	}
	for _, char := range rel {
		if char < 0x20 || char == 0x7f {
			return "", fmt.Errorf("%w: control character in template path", ErrRulePath)
		}
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == "." || clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("%w: path traversal", ErrRulePath)
	}
	if ext := strings.ToLower(filepath.Ext(clean)); ext != ".yaml" && ext != ".yml" {
		return "", contract.Invalid("template path must end in .yaml or .yml")
	}
	return clean, nil
}

func (s *TemplateStore) Create(rel string, data []byte) (string, TemplateMetadata, error) {
	meta, err := ValidateNucleiTemplate(data)
	if err != nil {
		return "", TemplateMetadata{}, err
	}
	if s.root == "" || s.root == "." {
		return "", TemplateMetadata{}, contract.Invalid("managed template root is not configured")
	}
	rel, err = cleanTemplateRelative(rel, meta.ID)
	if err != nil {
		return "", TemplateMetadata{}, err
	}
	dst := filepath.Join(s.root, rel)
	if !PathWithin(s.root, dst) {
		return "", TemplateMetadata{}, ErrRulePath
	}
	if _, err := os.Lstat(dst); err == nil {
		return "", TemplateMetadata{}, ErrRuleConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", TemplateMetadata{}, err
	}
	disabled := filepath.Join(s.DisabledRoot(), rel)
	if _, err := os.Lstat(disabled); err == nil {
		return "", TemplateMetadata{}, ErrRuleConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", TemplateMetadata{}, err
	}
	dst, err = prepareDestination(s.root, dst)
	if err != nil {
		return "", TemplateMetadata{}, err
	}
	if err := atomicWriteFile(dst, data, 0o644); err != nil {
		return "", TemplateMetadata{}, err
	}
	return dst, meta, nil
}

// Import atomically writes a YAML entry from a trusted release archive. It is
// intentionally less opinionated than Create (community releases may contain
// new nuclei protocol keys), but retains size, UTF-8, id and path protections.
func (s *TemplateStore) Import(rel string, data []byte) (string, error) {
	if _, err := ParseNucleiTemplate(data); err != nil {
		return "", err
	}
	rel, err := cleanTemplateRelative(rel, "template")
	if err != nil {
		return "", err
	}
	if s.root == "" || s.root == "." {
		return "", contract.Invalid("managed template root is not configured")
	}
	dst := filepath.Join(s.root, rel)
	if !PathWithin(s.root, dst) {
		return "", ErrRulePath
	}
	dst, err = prepareDestination(s.root, dst)
	if err != nil {
		return "", err
	}
	return dst, atomicWriteFile(dst, data, 0o644)
}

func (s *TemplateStore) Update(path string, data []byte) (TemplateMetadata, error) {
	meta, err := ValidateNucleiTemplate(data)
	if err != nil {
		return TemplateMetadata{}, err
	}
	root, resolved, err := s.managedExisting(path)
	if err != nil {
		return TemplateMetadata{}, err
	}
	if _, err := prepareDestination(root, resolved); err != nil {
		return TemplateMetadata{}, err
	}
	return meta, atomicWriteFile(resolved, data, 0o644)
}

func (s *TemplateStore) Delete(path string) error {
	_, resolved, err := s.managedExisting(path)
	if err != nil {
		return err
	}
	return os.Remove(resolved)
}

// SetEnabled moves managed YAML between the scanned root and a sibling data
// directory. The disabled directory is never added to VulnTemplateDirs.
func (s *TemplateStore) SetEnabled(path string, enabled bool) (string, error) {
	root, resolved, err := s.managedExisting(path)
	if err != nil {
		return "", err
	}
	currentlyEnabled := PathWithin(s.root, resolved) && root == s.root
	if currentlyEnabled == enabled {
		return resolved, nil
	}
	destinationRoot := s.DisabledRoot()
	if enabled {
		destinationRoot = s.root
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil {
		return "", err
	}
	dst := filepath.Join(destinationRoot, rel)
	if _, err := os.Lstat(dst); err == nil {
		return "", ErrRuleConflict
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	dst, err = prepareDestination(destinationRoot, dst)
	if err != nil {
		return "", err
	}
	if err := os.Rename(resolved, dst); err != nil {
		return "", err
	}
	return dst, nil
}

// StageDryRun copies one validated template into a server-generated directory.
// The request path is never placed in the scan override. The directory is kept
// for asynchronous workers; failed scan creation removes it in the API layer.
func (s *TemplateStore) StageDryRun(data []byte) (string, error) {
	if _, err := ValidateNucleiTemplate(data); err != nil {
		return "", err
	}
	root := s.DryRunRoot()
	if root == "" {
		return "", contract.Invalid("managed template root is not configured")
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	// Reject an operator/data-directory symlink switched after startup.
	if info, err := os.Lstat(root); err != nil {
		return "", err
	} else if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return "", fmt.Errorf("%w: invalid dry-run root", ErrRulePath)
	}
	dir, err := os.MkdirTemp(root, "scan-")
	if err != nil {
		return "", err
	}
	if err := atomicWriteFile(filepath.Join(dir, "template.yaml"), data, 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return dir, nil
}
