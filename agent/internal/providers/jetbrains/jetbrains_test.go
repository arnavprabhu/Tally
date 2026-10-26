package jetbrains

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const quotaXML = `<application>
  <component name="AIAssistantQuotaManager2">
    <option name="nextRefill" value="{&#10;  &quot;type&quot;: &quot;Known&quot;,&#10;  &quot;next&quot;: &quot;2026-11-01T00:00:00Z&quot;,&#10;  &quot;tariff&quot;: {&quot;amount&quot;: &quot;1000000&quot;, &quot;duration&quot;: &quot;PT720H&quot;}}" />
    <option name="quotaInfo" value="{&#10;  &quot;type&quot;: &quot;Available&quot;,&#10;  &quot;current&quot;: &quot;300000&quot;,&#10;  &quot;maximum&quot;: &quot;6490000&quot;,&#10;  &quot;tariffQuota&quot;: {&quot;current&quot;: &quot;250000&quot;, &quot;maximum&quot;: &quot;1000000&quot;, &quot;available&quot;: &quot;750000&quot;},&#10;  &quot;topUpQuota&quot;: {&quot;current&quot;: &quot;50000&quot;, &quot;maximum&quot;: &quot;5490000&quot;, &quot;available&quot;: &quot;5440000&quot;}}" />
  </component>
</application>`

func TestJetBrainsQuotaXML(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, "Library", "Application Support", "JetBrains", "GoLand2026.2", "options")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, quotaFile), []byte(quotaXML), 0o644)
	env := idekit.TestEnv(home, nil, "")
	if f, label := findQuotaFile(env); f == "" || label != "GoLand 2026.2" {
		t.Fatal(f, label)
	}
	res, err := collect(context.Background(), env)
	if err != nil {
		t.Fatal(err)
	}
	m := res.Limits[0]
	if *m.Used != 2.5 || *m.Limit != 10 || *m.UsedPercent != 25 || m.ResetsAt == nil {
		t.Fatalf("%+v", m)
	}
	if *res.Limits[1].Limit != 54.4 || res.Accounts[0].Label != "GoLand 2026.2" {
		t.Fatalf("%+v %+v", res.Limits[1], res.Accounts)
	}
}
