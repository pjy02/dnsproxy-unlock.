package rules

import "testing"

func TestConvertQuotedYAMLRule(t *testing.T) {
	item := ConvertLine("- 'DOMAIN-SUFFIX,Example.COM'", "https://dns.example/doh", "test")
	if item.Rule != "[/example.com/]https://dns.example/doh" {
		t.Fatalf("unexpected rule: %q, ignored=%q", item.Rule, item.Ignored)
	}
}

func TestConvertIgnoresNonDomainRules(t *testing.T) {
	item := ConvertLine("IP-CIDR,1.1.1.0/24,no-resolve", "1.1.1.1:53", "test")
	if item.Rule != "" || item.Ignored == "" {
		t.Fatalf("unexpected conversion: %#v", item)
	}
}

func TestDomainValidation(t *testing.T) {
	for _, invalid := range []string{"a..example.com", "-a.example.com", "a-.example.com", "1.1.1.1"} {
		if validDomain(invalid) {
			t.Fatalf("validDomain(%q) unexpectedly succeeded", invalid)
		}
	}
}
