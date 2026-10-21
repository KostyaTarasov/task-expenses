package main

import (
	"fmt"
	"os"

	"github.com/KostyaTarasov/task-expenses/internal/tsgen"
)

func main() {
	out, err := tsgen.Generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile("web/src/api-types.ts", []byte(out), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
