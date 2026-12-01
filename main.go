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

	_, _ = fmt.Fprintf(stdout, "Found SBoM file: %s\n", sbomPath)

	err = dependencyValidator.ParseSBOM(sbomPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "Failed to parse SBoM: %v\n", err)
		return 1
	}

	_ = dependencyValidator.GetAssetVersions()

	outdated := dependencyValidator.CheckDependencies()

	if len(outdated) > 0 {
		_, _ = fmt.Fprintln(stdout, "\n"+internal.TextColorRed+"The following dependencies are outdated:")
		for _, msg := range outdated {
			_, _ = fmt.Fprintln(stdout, " - "+msg)
		}
		_, _ = fmt.Fprint(stdout, internal.TextColorReset)
		return 1
	}

	_, _ = fmt.Fprintln(stdout, "\n"+internal.TextColorGreen+"All dependencies are up to date."+internal.TextColorReset)
	return 0
}
