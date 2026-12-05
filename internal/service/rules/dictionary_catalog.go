package rules

// dictionary_catalog.go is the single product registry of dictionaries. The
// three dictionaries are fixed by the product: operators append/delete
// entries, they never create new dictionaries, and every scanner consumer
// reads the PostgreSQL rows through DictionaryService (the file-override era
// is gone).

import "strings"

// Stored dictionary_entry kinds.
const (
	DictionaryKindEntry    = "entry"
	DictionaryKindUsername = "username"
	DictionaryKindPassword = "password"
)

// Dictionary families. A family with Kind=entry stores exactly one kind
// ("entry"); the credential family stores the username/password halves.
const (
	DictionaryFamilyEntry      = "entry"
	DictionaryFamilyCredential = "credential"
)

// DictionaryDef describes one fixed dictionary: its identity (name/title,
// shown in the console), its family/kind and the rules-data seed files that
// prime a fresh deployment.
type DictionaryDef struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Family is "entry" (wordlist) or "credential" (username/password).
	Family string `json:"family"`
	// Kind is the stored entry kind for wordlists ("entry"); empty for the
	// credential family (which stores username/password rows).
	Kind string `json:"kind"`
	// Seed paths are rules-data assets under <data>/rules/, read via the
	// rulesdata loader at boot (Seed) and on explicit Reset.
	EntrySeeds    []string `json:"-"`
	UsernameSeeds []string `json:"-"`
	PasswordSeeds []string `json:"-"`
}

// dictionaryCatalog is the fixed registry. Names are stable product
// identifiers (scanner adapters request these exact names).
var dictionaryCatalog = []DictionaryDef{
	{
		Name:  "subdomain-brute",
		Title: "子域名爆破字典",
		Description: "主动子域名爆破（generate 阶段）的候选词，word×根域展开；" +
			"留空时阶段自然跳过。",
		Family:     DictionaryFamilyEntry,
		Kind:       DictionaryKindEntry,
		EntrySeeds: []string{"dicts/brute-words.txt"},
	},
	{
		Name:  "web-dir",
		Title: "Web目录字典",
		Description: "目录/文件 fuzz 阶段的路径候选（fuzz-paths + CMS 后台 + 常见备份文件" +
			"合并去重）；留空时回退适配器内置默认词表。",
		Family: DictionaryFamilyEntry,
		Kind:   DictionaryKindEntry,
		EntrySeeds: []string{
			"dicts/fuzz-paths.txt",
			"dicts/dictionaries/cms-admin-paths.txt",
			"dicts/dictionaries/common-backup-files.txt",
		},
	},
	{
		Name:  "weak-password",
		Title: "弱口令字典",
		Description: "弱口令探测的用户名与密码候选（公开常见弱口令与产品出厂默认口令），" +
			"用户名/密码两类分别维护。",
		Family:        DictionaryFamilyCredential,
		UsernameSeeds: []string{"dicts/dictionaries/top-usernames.txt"},
		PasswordSeeds: []string{"dicts/dictionaries/weak-passwords.txt"},
	},
}

// DictionaryCatalog returns the fixed registry (a copy; callers cannot mutate
// the product catalog).
func DictionaryCatalog() []DictionaryDef {
	out := make([]DictionaryDef, len(dictionaryCatalog))
	copy(out, dictionaryCatalog)
	return out
}

// DictionaryDefByName resolves one catalog entry.
func DictionaryDefByName(name string) (DictionaryDef, bool) {
	for _, def := range dictionaryCatalog {
		if def.Name == name {
			return def, true
		}
	}
	return DictionaryDef{}, false
}

// resolveDictionaryKind normalizes the caller-supplied kind against the
// catalog definition: wordlists are always "entry" (any kind hint collapses
// to entry), the credential family requires username|password.
func resolveDictionaryKind(def DictionaryDef, kind string) (string, bool) {
	kind = strings.ToLower(strings.TrimSpace(kind))
	if def.Family == DictionaryFamilyEntry {
		return DictionaryKindEntry, true
	}
	switch kind {
	case DictionaryKindUsername, DictionaryKindPassword:
		return kind, true
	default:
		return "", false
	}
}
