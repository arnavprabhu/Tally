package main

import (
	"os"

	"github.com/arnavprabhu/tally/agent/internal/cli"
	_ "github.com/arnavprabhu/tally/agent/internal/providers/all"
)

// Set at build time:
//
//	-ldflags "-X main.version=0.1.0 -X main.defaultServer=https://tally.example.com"
//
// defaultServer is the server `tally login` uses when none is given. Release builds set
// it to the URL of the install they are built for (scripts/default-server.sh).
var (
	version       = "dev"
	defaultServer = "http://localhost:3000"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], cli.Build{Version: version, DefaultServer: defaultServer}))
}
