// Command colmena runs the Colmena go-to-market pipelines.
package main

import (
	"fmt"
	"os"

	"github.com/EfraHdz-git/colmena/internal/version"
)

const usage = `colmena: deterministic orchestration for go-to-market agents

Usage:
  colmena version    print the version

More commands arrive with each roadmap phase (see docs/ROADMAP.md).
`

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		fmt.Print(usage)
		return 0
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println("colmena", version.Version)
		return 0
	case "help", "--help", "-h":
		fmt.Print(usage)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "colmena: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}
