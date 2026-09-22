package discovery

import (
	"os"
	"strings"
)

// defaultBruteWords is the embedded subdomain bruteforce wordlist: a curated
// bug-bounty / HVV set (env tiers, business words, common middleware and
// corporate portals). alterx's Enrich mode adds its own permutations on top.
var defaultBruteWords = []string{
	"www", "api", "app", "admin", "manage", "portal", "console", "backend",
	"gateway", "auth", "sso", "login", "id", "account", "user", "member",
	"oa", "crm", "erp", "hr", "mail", "webmail", "smtp", "imap", "pop",
	"vpn", "ssl", "remote", "ras", "jump", "bastion", "fort",
	"dev", "sit", "uat", "test", "testing", "stag", "staging", "pre", "prod",
	"gray", "beta", "demo", "sandbox", "internal", "intranet", "corp",
	"cdn", "static", "img", "image", "images", "file", "files", "download",
	"download2", "docs", "doc", "wiki", "help", "support", "kb",
	"git", "gitlab", "gitea", "svn", "jenkins", "ci", "cd", "build",
	"sonar", "nexus", "harbor", "registry", "docker", "k8s", "kube",
	"grafana", "kibana", "elastic", "es", "log", "logs", "logstash",
	"prometheus", "alert", "alertmanager", "zabbix", "nagios",
	"nacos", "eureka", "consul", "apollo", "config", "conf", "xxljob", "job",
	"mq", "rocketmq", "rabbit", "kafka", "zookeeper", "redis", "memcache",
	"mysql", "oracle", "mssql", "mongo", "postgres", "pg", "db", "dba",
	"pay", "payment", "trade", "order", "shop", "mall", "store", "goods",
	"mp", "wap", "m", "h5", "mobile", "android", "ios", "applet", "mini",
	"weixin", "wx", "wechat", "alipay", "union",
	"monitor", "trace", "skywalking", "cat", "apm", "metric",
	"backup", "bak", "old", "new", "v2", "www2", "beta2",
	"sql", "report", "bi", "data", "bigdata", "etl", "flink", "spark", "hive",
	"fileserver", "nas", "share", "smb", "ftp", "sftp", "tftp", "nfs",
	"proxy", "nginx", "lb", "loadbalance", "caddy", "traefik",
	"test1", "test2", "dev1", "dev2", "uat1", "uat2",
	"main", "master", "server", "node", "node1", "node2", "web1", "web2",
	"service", "services", "task", "tasks", "queue", "worker", "cron",
	"open", "public", "private", "secure", "security", "safe",
	"bbs", "forum", "blog", "cms", "forum", "ask", "faq",
	"chat", "im", "message", "sms", "push", "notify",
	"search", "solr", "es-search", "index",
	"face", "ocr", "ai", "ml", "llm", "gpt", "model",
	"report-api", "reportweb", "operation", "ops", "servicedesk",
	"res", "resource", "upload", "media", "video", "vod", "live", "stream",
	"third", "partner", "agent", "agents", "channel", "channels",
}

// DefaultBruteWords returns the embedded bruteforce wordlist.
func DefaultBruteWords() []string {
	out := make([]string, len(defaultBruteWords))
	copy(out, defaultBruteWords)
	return out
}

// LoadBruteWords loads the bruteforce wordlist: a custom file (one word per
// line) when path is set, the embedded curated set otherwise.
func LoadBruteWords(path string) ([]string, error) {
	if path == "" {
		return DefaultBruteWords(), nil
	}
	b, err := os.ReadFile(path) // #nosec G304 -- operator-supplied config path, not scan input
	if err != nil {
		return nil, err
	}
	var out []string
	for _, line := range strings.Split(string(b), "\n") {
		if w := strings.ToLower(strings.TrimSpace(line)); w != "" && !strings.HasPrefix(w, "#") {
			out = append(out, w)
		}
	}
	if len(out) == 0 {
		return DefaultBruteWords(), nil
	}
	return out, nil
}
