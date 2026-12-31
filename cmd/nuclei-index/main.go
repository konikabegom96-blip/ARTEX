// Command nuclei-index builds the read-only searchable index used by the panel
// from a directory of nuclei YAML templates. It never runs a template and never
// changes the template collection.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"github.com/Autumn-27/artex/nuclei"
)

func main() {
	templatesDir := flag.String("templates", "", "directory containing nuclei YAML templates")
	outPath := flag.String("out", "", "output SQLite index path")
	flag.Parse()
	if *templatesDir == "" || *outPath == "" {
		flag.Usage()
		os.Exit(2)
	}
	stats, err := nuclei.Build(context.Background(), *templatesDir, *outPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "build nuclei index: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("nuclei index built: yaml_files=%d templates=%d skipped=%d parse_errors=%d large_files=%d bytes=%d duration=%s\n",
		stats.YAMLFiles, stats.Templates, stats.Skipped, stats.ParseErrors, stats.LargeFiles, stats.Bytes, stats.Duration.Round(0))
	if stats.FirstProblem != "" {
		fmt.Fprintf(os.Stderr, "first skipped/error file: %s\n", stats.FirstProblem)
	}
}
