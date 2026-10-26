// Package jetbrains reports JetBrains AI monthly credit quota from the IDE's local
// AIAssistantQuotaManager2.xml (most recently modified across installed JetBrains IDEs /
// Android Studio). Units: 100,000 quota units = 1 AI credit (= $1).
// Port of CodexBar Providers/JetBrains (XML source; idea.log refresh not ported).
package jetbrains

import (
	"context"
	"encoding/json"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const (
	id             = "jetbrains"
	quotaFile      = "AIAssistantQuotaManager2.xml"
	unitsPerCredit = 100000.0
)

var idePrefixes = []struct{ dir, name string }{
	{"IntelliJIdea", "IntelliJ IDEA"}, {"PyCharm", "PyCharm"}, {"WebStorm", "WebStorm"}, {"GoLand", "GoLand"},
	{"CLion", "CLion"}, {"DataGrip", "DataGrip"}, {"RubyMine", "RubyMine"}, {"Rider", "Rider"},
	{"PhpStorm", "PhpStorm"}, {"AppCode", "AppCode"}, {"Fleet", "Fleet"}, {"AndroidStudio", "Android Studio"},
	{"RustRover", "RustRover"}, {"Aqua", "Aqua"}, {"DataSpell", "DataSpell"},
}

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "JetBrains AI",
			Kinds:       []core.Kind{core.KindLocalLogs},
			DefaultOn:   true,
			Description: "JetBrains AI monthly credits and top-up balance",
			Docs:        "Reads <IDE config>/options/AIAssistantQuotaManager2.xml written by JetBrains IDEs with AI Assistant",
		},
		DetectFn:  func(env *core.Env) bool { f, _ := findQuotaFile(env); return f != "" },
		CollectFn: collect,
	})
}

func baseDirs(env *core.Env) []string {
	h := idekit.Home(env)
	if idekit.GOOS(env) == "darwin" {
		return []string{filepath.Join(h, "Library", "Application Support", "JetBrains"), filepath.Join(h, "Library", "Application Support", "Google")}
	}
	return []string{filepath.Join(idekit.ConfigHome(env), "JetBrains"), filepath.Join(h, ".local", "share", "JetBrains"), filepath.Join(idekit.ConfigHome(env), "Google")}
}

// findQuotaFile returns the most recently modified quota XML and its IDE label.
func findQuotaFile(env *core.Env) (string, string) {
	if p := idekit.Opt(env, "path"); p != "" {
		return filepath.Join(p, "options", quotaFile), ""
	}
	var best, label string
	var bestT time.Time
	for _, base := range baseDirs(env) {
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := ""
			for _, p := range idePrefixes {
				if strings.HasPrefix(e.Name(), p.dir) {
					name = p.name + " " + strings.TrimPrefix(e.Name(), p.dir)
					break
				}
			}
			if name == "" {
				continue
			}
			f := filepath.Join(base, e.Name(), "options", quotaFile)
			st, err := os.Stat(f)
			if err == nil && st.ModTime().After(bestT) {
				best, label, bestT = f, strings.TrimSpace(name), st.ModTime()
			}
		}
	}
	return best, label
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	f, label := findQuotaFile(env)
	if f == "" {
		return nil, idekit.Errf(id, "no JetBrains IDE with AI Assistant quota file found")
	}
	data, err := os.ReadFile(f)
	if err != nil {
		return nil, idekit.Errf(id, "read quota file: %v", err)
	}
	return parseXML(string(data), label)
}

var componentRE = regexp.MustCompile(`<component[^>]*name\s*=\s*["']AIAssistantQuotaManager2["'][^>]*>([\s\S]*?)</component>`)

func optionValue(content, name string) string {
	for _, pat := range []string{
		`<option[^>]*name\s*=\s*["']` + name + `["'][^>]*value\s*=\s*"([^"]*)"`,
		`<option[^>]*value\s*=\s*"([^"]*)"[^>]*name\s*=\s*["']` + name + `["']`,
	} {
		if m := regexp.MustCompile(pat).FindStringSubmatch(content); m != nil {
			return html.UnescapeString(m[1])
		}
	}
	return ""
}

func num(m map[string]any, k string) (float64, bool) { return idekit.Num(m[k]) }

func parseXML(xml, ideLabel string) (*core.Result, error) {
	m := componentRE.FindStringSubmatch(xml)
	if m == nil {
		return nil, idekit.Errf(id, "no AIAssistantQuotaManager2 component")
	}
	qi := optionValue(m[1], "quotaInfo")
	if qi == "" {
		return nil, idekit.Errf(id, "no quota information")
	}
	var quota map[string]any
	if err := json.Unmarshal([]byte(qi), &quota); err != nil {
		return nil, idekit.Errf(id, "quotaInfo JSON: %v", err)
	}
	var refill map[string]any
	if nr := optionValue(m[1], "nextRefill"); nr != "" {
		_ = json.Unmarshal([]byte(nr), &refill)
	}
	used, okU := num(idekit.Obj(quota["tariffQuota"]), "current")
	max, okM := num(idekit.Obj(quota["tariffQuota"]), "maximum")
	if !okU || !okM {
		used, okU = num(quota, "current")
		max, okM = num(quota, "maximum")
	}
	if !okU || !okM {
		return nil, idekit.Errf(id, "quota values missing")
	}
	b := idekit.NewBuilder(id).Account("", ideLabel, "", core.BillingSubscription, nil)
	b.Amount("monthly", "Monthly AI credits", "credits", used/unitsPerCredit, max/unitsPerCredit, idekit.TimeP(refill["next"]))
	if tu := idekit.Obj(quota["topUpQuota"]); tu != nil {
		if avail, ok := num(tu, "available"); ok && avail >= 0 {
			if mx, ok := num(tu, "maximum"); ok && mx > 0 {
				b.Balance("topup", "Top-up credits", "credits", avail/unitsPerCredit, nil)
			}
		}
	}
	return b.Result(), nil
}
