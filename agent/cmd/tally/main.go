package main

import (
	"fmt"

	"github.com/arnavprabhu/tally/agent/internal/core"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/all"
)

// Placeholder — replaced by the agent-core worker.
func main() { fmt.Println(len(core.All()), "providers") }
