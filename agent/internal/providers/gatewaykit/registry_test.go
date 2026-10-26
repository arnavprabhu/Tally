package gatewaykit_test

import (
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/core"

	_ "github.com/arnavprabhu/tally/agent/internal/providers/abacus"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/abliteration"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/aerostack"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/aiand"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/aixy"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/atlascloud"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/bifrost"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/chatbox"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/clawrouter"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/cosmic"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/deepgram"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/elevenlabs"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/exa"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/fal"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/flora"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/futureagi"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/huggingface"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/langdock"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/linkup"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/litellm"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/lithosai"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/llmman"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/llmproxy"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/munito"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/neuralwatt"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/parallel"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/poe"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/replicate"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/sailresearch"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/sofya"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/soniox"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/sub2api"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/tavily"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/tinyapi"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/typesafe"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/vercel"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/wayfinder"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/xapi"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/zenmux"
)

var ids = []string{"elevenlabs", "deepgram", "soniox", "replicate", "fal", "huggingface", "exa", "tavily", "linkup",
	"parallel", "vercel", "litellm", "llmproxy", "bifrost", "clawrouter", "zenmux", "sub2api", "poe", "abacus",
	"atlascloud", "aerostack", "aiand", "aixy", "abliteration", "chatbox", "cosmic", "flora", "futureagi", "langdock",
	"lithosai", "llmman", "munito", "neuralwatt", "sailresearch", "sofya", "tinyapi", "typesafe", "wayfinder", "xapi"}

func TestAllRegistered(t *testing.T) {
	if len(ids) != 39 {
		t.Fatalf("expected 39 ids, have %d", len(ids))
	}
	for _, id := range ids {
		p, ok := core.Get(id)
		if !ok {
			t.Errorf("%s not registered", id)
			continue
		}
		info := p.Info()
		if info.ID != id || info.Name == "" || len(info.Kinds) == 0 || info.Description == "" || info.Docs == "" {
			t.Errorf("%s: incomplete Info %+v", id, info)
		}
		// Detect must be false with no key and no options (no env vars set in tests).
		env := (&core.Env{Home: t.TempDir()}).WithAPIKey("")
		if id != "huggingface" && p.Detect(env) {
			t.Errorf("%s: Detect true without credentials", id)
		}
	}
}
