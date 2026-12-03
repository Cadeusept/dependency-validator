// Command dependency-validator generates CycloneDX SBOMs and compares their
// dependencies with the latest semantic-version tags in source repositories.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/Cadeusept/dependency-validator/internal"
	"github.com/Cadeusept/dependency-validator/internal/report"
	"github.com/Cadeusept/dependency-validator/internal/usecases/dependency_validator"
	"github.com/Cadeusept/dependency-validator/internal/usecases/sbom_generator"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("dependency-validator", flag.ContinueOnError)
	flags.SetOutput(stderr)
	genSBOM := flags.Bool("gen-sbom", false, "Generate a CycloneDX JSON SBOM of the current directory in bom.json and exit")
	format := flags.String("format", "text", "Validation report format: text or json")
	var outputPath string
	flags.StringVar(&outputPath, "out", "", "Write the validation report to a file instead of stdout")
	flags.StringVar(&outputPath, "o", "", "Alias for --out")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "Unexpected argument: %s\n", flags.Arg(0))
		return 1
	}
	if *format != "text" && *format != "json" {
		_, _ = fmt.Fprintf(stderr, "Unsupported report format %q: use text or json\n", *format)
		return 2
	}
	reportFlags := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "format" || f.Name == "out" || f.Name == "o" {
			reportFlags = true
		}
	})
	if *genSBOM && reportFlags {
		_, _ = fmt.Fprintln(stderr, "--format and --out/-o apply to validation reports and cannot be combined with --gen-sbom")
		return 2
	}
	if *genSBOM {
		if err := sbom_generator.Generate(context.Background(), ".", "bom.json"); err != nil {
			_, _ = fmt.Fprintf(stderr, "Failed to generate SBoM: %v\n", err)
			return 1
		}
		_, _ = fmt.Fprintln(stdout, "Generated SBoM file: bom.json")
		return 0
	}

	cfg, err := internal.LoadConfig(".dependency-validator-config.yaml")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to load .dependency-validator-config.yaml: %v\n", err)
		return 1
	}

	dependencyValidator := dependency_validator.NewUsecase(cfg.Repos)

	sbomPath, err := dependencyValidator.DetectSBOM(".")
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Error detecting SBoM: %v\n", err)
		return 1
	}

	err = dependencyValidator.ParseSBOM(sbomPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to parse SBoM: %v\n", err)
		return 1
	}

	_ = dependencyValidator.GetAssetVersions()

	result, err := dependencyValidator.BuildReport(sbomPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to check dependencies: %v\n", err)
		return 1
	}
	if outputPath == "" {
		err = report.Write(stdout, *format, result)
	} else {
		err = report.Save(outputPath, *format, result)
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to write report: %v\n", err)
		return 1
	}
	if result.HasFailures() {
		return 1
	}
	return 0
}
