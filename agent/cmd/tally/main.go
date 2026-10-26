package main

import (
	"os"

	"github.com/arnavprabhu/tally/agent/internal/cli"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/all"
)

// Set at build time:
//
//	-ldflags "-X main.version=0.1.0 -X main.defaultServer=https://tally.example.com"
var (
	version       = "dev"
	defaultServer = "https://tally.example.com"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], cli.Build{Version: version, DefaultServer: defaultServer}))
}
