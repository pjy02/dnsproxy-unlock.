package rules

import (
	"fmt"
	"net"
	"strings"
)

type Converted struct {
	Rule    string
	Domain  string
	Ignored string
}

func ConvertLine(line, upstream, group string) Converted {
	original := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
	line = original
	if strings.HasPrefix(line, "-") {
		line = strings.TrimSpace(strings.TrimPrefix(line, "-"))
	}
	line = strings.TrimSpace(strings.Trim(line, "'\""))
	if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "//") || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "payload:") {
		return Converted{}
	}
	parts := strings.Split(line, ",")
	if len(parts) < 2 {
		return Converted{Ignored: fmt.Sprintf("[%s] unsupported: %s", group, original)}
	}
	typ := strings.ToUpper(strings.TrimSpace(strings.Trim(parts[0], "'\"")))
	value := cleanDomain(parts[1])
	switch typ {
	case "DOMAIN", "DOMAIN-SUFFIX":
		if !validDomain(value) {
			return Converted{Ignored: fmt.Sprintf("[%s] invalid domain: %s", group, original)}
		}
		return Converted{Rule: "[/" + value + "/]" + upstream, Domain: value}
	case "DOMAIN-KEYWORD", "DOMAIN-WILDCARD":
		return Converted{Ignored: fmt.Sprintf("[%s] ignored %s: %s", group, typ, original)}
	default:
		return Converted{Ignored: fmt.Sprintf("[%s] ignored non-domain rule: %s", group, original)}
	}
}

func cleanDomain(value string) string {
	value = strings.ToLower(strings.TrimSpace(strings.Trim(value, "'\"")))
	value = strings.TrimPrefix(value, "+.")
	value = strings.TrimPrefix(value, "*.")
	return strings.TrimSuffix(value, ".")
}

func validDomain(domain string) bool {
	if len(domain) == 0 || len(domain) > 253 || net.ParseIP(domain) != nil {
		return false
	}
	for _, label := range strings.Split(domain, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' && r != '_' {
				return false
			}
		}
	}
	return true
}
