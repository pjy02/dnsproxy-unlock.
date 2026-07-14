package upstream

import "testing"

func TestValidateRejectsMalformedIPv6(t *testing.T) {
	for _, value := range []string{"::::", "[::::]:53", "999.1.1.1:53", "http://dns.example/dns-query"} {
		if err := Validate(value); err == nil {
			t.Fatalf("Validate(%q) unexpectedly succeeded", value)
		}
	}
}

func TestNormalizeIP(t *testing.T) {
	tests := map[string]string{
		"1.1.1.1":     "1.1.1.1:53",
		"2001:db8::1": "[2001:db8::1]:53",
	}
	for input, expected := range tests {
		if actual := Normalize(input); actual != expected {
			t.Fatalf("Normalize(%q)=%q, want %q", input, actual, expected)
		}
		if err := Validate(expected); err != nil {
			t.Fatalf("Validate(%q): %v", expected, err)
		}
	}
}
