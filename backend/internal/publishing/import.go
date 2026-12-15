package publishing

import (
	"path"
	"strings"
)

// ValidSourceDocument checks an offline submission against the collector's
// canonical URL rules, not its runtime egress allowlist. No fetch is authorized.
func ValidSourceDocument(raw string) bool {
	u, ok := validEndpoint(raw)
	if !ok || u.Path == "/" || strings.Contains(u.Host, ",") || strings.EqualFold(path.Base(u.Path), "search") {
		return false
	}
	for key := range u.Query() {
		switch strings.ToLower(key) {
		case "q", "query", "search", "keyword", "keywords":
			return false
		}
	}
	if strings.EqualFold(u.Host, "localhost") {
		return false
	}
	return (Collector{Hosts: u.Host}).allowed(raw)
}
