package app

import (
	"fmt"
	"os"
	"runtime"
)

// RunMain is the process entry point: with no arguments it speaks MCP over
// stdio; with a subcommand it acts as the CLI; the hidden __bridge-daemon
// subcommand runs the detached bridge daemon.
func RunMain() int {
	args := os.Args[1:]
	if len(args) > 0 && args[0] == "__bridge-daemon" {
		if err := RunBridgeDaemon(); err != nil {
			fmt.Fprintln(os.Stderr, "Fatal:", err)
			return 1
		}
		return 0
	}
	if len(args) == 0 {
		if err := runMCPServer(); err != nil {
			fmt.Fprintf(os.Stderr, "Fatal: %s\n", err.Error())
			return 1
		}
		return 0
	}
	return runCLI(args)
}

func goVersionString() string {
	return runtime.Version()
}
