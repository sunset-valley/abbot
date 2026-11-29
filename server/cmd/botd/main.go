// Command botd is the daemon that runs agents on a computer. It dials out to
// the server and runs provider CLIs locally; pairing and turns arrive in M1.
package main

import (
	"fmt"
	"os"

	"github.com/sunset-valley/abbot/server/internal/version"
)

const usage = `usage: botd <command>

commands:
  version   print the botd version
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(version.Version)
	default:
		fmt.Fprintf(os.Stderr, "botd: unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
}
