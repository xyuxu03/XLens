package ffuf

// DefaultWordlist is the embedded common-paths wordlist (~250 entries) used
// when adapters.ffuf.wordlist is empty. It covers the highest-signal paths a
// red team checks first: admin/config panels, well-known endpoints, common
// frameworks, backup files, and API/doc surfaces. Operators wanting deeper
// coverage point adapters.ffuf.wordlist at a SecLists file.
//
// Entries have no leading slash; ffuf substitutes them into the FUZZ keyword
// of "<root>/FUZZ".
func DefaultWordlist() []string {
	return []string{
		// admin / config panels
		"admin", "admin/", "administrator", "admin/login", "admin/index",
		"admin.php", "admin.html", "admin/admin", "admin/config",
		"manager", "manager/html", "console", "panel", "dashboard",
		"wp-admin", "wp-admin/login.php", "wp-login.php",
		"phpmyadmin", "phpMyAdmin", "pma", "mysql", "adminer.php",
		// config / env / backup
		".env", "config", "config.php", "config.json", "config.yaml",
		"configuration", "conf", "settings", "settings.php", "settings.json",
		"backup", "backup.zip", "backup.tar.gz", "backup.sql", "db.sql",
		"dump.sql", "data.sql", "database.sql",
		".git", ".git/config", ".git/HEAD", ".git/index",
		".svn", ".svn/entries", ".hg", ".bzr",
		".DS_Store", "web.config", "robots.txt", "sitemap.xml", "sitemap.txt",
		"crossdomain.xml", "clientaccesspolicy.xml",
		// well-known
		".well-known", ".well-known/security.txt", ".well-known/openid-configuration",
		".well-known/openid-configuration", "security.txt",
		// api / docs
		"api", "api/v1", "api/v2", "api/v3", "api/login", "api/users",
		"api/swagger", "api/swagger.json", "api-docs", "api-docs.json",
		"swagger", "swagger.json", "swagger-ui", "swagger-ui.html",
		"openapi.json", "v1/api-docs", "graphql", "graphiql",
		"docs", "redoc", "help",
		// auth / login
		"login", "login.php", "login.html", "signin", "sign-in",
		"register", "signup", "sign-up", "oauth", "oauth/authorize",
		"auth", "auth/login", "sso", "saml", "saml/login",
		// common frameworks / apps
		"index.php", "index.html", "index.htm", "default.html",
		"info.php", "phpinfo.php", "test.php", "test.html",
		"status", "status.php", "health", "healthz", "healthcheck",
		"metrics", "metrics/prometheus", "actuator", "actuator/health",
		"actuator/env", "actuator/heapdump", "actuator/mappings",
		"jmx-console", "jolokia", "hawt.io",
		"struts", "struts2", "ognl",
		"jenkins", "jenkins/script", "jenkins/manage",
		"grafana", "grafana/login", "kibana", "kibana/app/kibana",
		"elasticsearch", "solr", "solr/admin",
		"nacos", "nacos/v1/auth/users", "eureka", "consul", "consul/ui",
		"zookeeper", "zookeeper/stat",
		"druid", "druid/index.html",
		"swagger-ui/index.html", "v2/api-docs", "v3/api-docs",
		// file / upload
		"upload", "upload.php", "uploads", "files", "file.php",
		"media", "images", "img", "static", "assets",
		// dev / debug
		"debug", "debug.php", "trace", "trace.php", "var",
		"phpmailer", "test", "demo", "example", "sample",
		// server status
		"server-status", "server-info", "status/",
		// cgi / cgi-bin
		"cgi-bin", "cgi-bin/php", "cgi-bin/php5", "cgi-bin/sh",
		// misc high-signal
		"old", "new", "tmp", "temp", "cache", "log", "logs",
		"log.txt", "logs.txt", "error.log", "access.log",
		"favicon.ico", "robots.txt", "crossdomain.xml",
		"WEB-INF/web.xml", "META-INF", "WEB-INF",
	}
}
