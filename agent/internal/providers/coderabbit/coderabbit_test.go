package coderabbit

import (
	"context"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestCodeRabbit(t *testing.T) {
	findCLI = func(*core.Env) string { return "/bin/coderabbit" }
	runCLI = func(context.Context, string) (string, error) {
		return "CodeRabbit Usage — current billing period\nOrganization  : Example Org\nUsage billing : inactive\nUser          : example-user\nYour reviews  : 25\nPeriod resets : 2026-09-30\n", nil
	}
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), nil, ""))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].Label != "Example Org" || *res.Limits[0].Used != 25 || res.Limits[0].ResetsAt == nil {
		t.Fatalf("%+v %+v", res.Accounts, res.Limits)
	}
	if _, err := parse("Error: not authenticated. Run coderabbit auth login"); err == nil {
		t.Fatal("expected login error")
	}
}
