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
// defaultServer is the fallback when neither $TALLY_SERVER nor the config names a server.
// Release builds leave it as it is: the installer tells each machine which server it
// belongs to (`tally server URL`), so one signed build works for every install.
var (
	version       = "dev"
	defaultServer = "http://localhost:3000"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], cli.Build{Version: version, DefaultServer: defaultServer}))
}
