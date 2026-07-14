package model

import (
	"strings"
	"testing"
)

func TestRuleURLEscapesGroupName(t *testing.T) {
	got := RuleURL("A/B")
	if !strings.Contains(got, "/A%2FB/A%2FB.list") {
		t.Fatalf("RuleURL did not escape the group name: %s", got)
	}
}
