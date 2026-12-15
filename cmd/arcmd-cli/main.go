// Command arcmd-cli is the standalone pure-CLI binary for ArcMD.
// It operates live over local IPC when the ArcMD desktop window is open, or
// directly against Space folders on disk when the desktop app is closed or not
// installed.
package main

import (
	"fmt"
	"os"

	"github.com/Ciao1019/ArcMD/internal/agent"
	"github.com/Ciao1019/ArcMD/internal/app"
	"github.com/Ciao1019/ArcMD/internal/cli"
	"github.com/Ciao1019/ArcMD/internal/sysproxy"
)

func main() {
	sysproxy.Install()
	agent.UserAgent = "ArcMD/" + app.Version
	cfg, err := cli.ResolveConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, "arcmd:", err)
		os.Exit(1)
	}
	os.Exit(cli.RunStandalone(os.Args[1:], cfg, os.Stdin, os.Stdout, os.Stderr))
}
