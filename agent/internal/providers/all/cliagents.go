package all // CLI coding-agent providers (owned by the cli-agents worker)

import (
	_ "github.com/arnavprabhu/tally/agent/internal/providers/amp"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/copilot"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/factory"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/gemini"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/kilo"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/kiro"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/opencode"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/opencodego"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/pi"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/qoder"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/uraioncode"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/xkiro"
)
