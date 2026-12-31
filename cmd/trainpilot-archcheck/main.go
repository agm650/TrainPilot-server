package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/agm650/TrainPilot-server/internal/architecture"
)

func main() {
	root := flag.String("root", ".", "repository root")
	graphOutput := flag.Bool("graph", false, "write the complete direct-import graph as JSON")
	flag.Parse()
	started := time.Now()
	graph, err := architecture.Inspect(*root)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	violations := architecture.Check(graph)
	if *graphOutput {
		if err := json.NewEncoder(os.Stdout).Encode(graph); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	for _, violation := range violations {
		fmt.Fprintln(os.Stderr, violation.String())
	}
	if len(violations) != 0 {
		os.Exit(1)
	}
	if !*graphOutput {
		fmt.Printf("architecture: %d files, %d imports, 0 violations (%s)\n", graph.Files, len(graph.Edges), time.Since(started).Round(time.Millisecond))
	}
}
