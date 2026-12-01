// Package sbom_generator generates CycloneDX SBOMs using the embedded Syft library.
package sbom_generator

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/anchore/syft/syft"
	"github.com/anchore/syft/syft/format/cyclonedxjson"
	"github.com/anchore/syft/syft/source"
	"github.com/anchore/syft/syft/source/directorysource"
	_ "modernc.org/sqlite" // Register the pure Go driver used by Syft's database catalogers.
)

// Generate scans dir and writes a CycloneDX JSON SBOM to outputPath. An existing
// output is replaced only after scanning and encoding have completed successfully.
// No external executables or network access are needed.
func Generate(ctx context.Context, dir, outputPath string) error {
	// Give Syft an absolute root and matching base so relative or symlinked
	// working directories cannot broaden the scan to an ancestor directory.
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return fmt.Errorf("resolve source directory: %w", err)
	}
	src, err := directorysource.New(directorysource.Config{Path: absDir, Base: absDir})
	if err != nil {
		return fmt.Errorf("open source directory: %w", err)
	}
	defer func() { _ = src.Close() }()
	return generateFromSource(ctx, src, outputPath)
}

func generateFromSource(ctx context.Context, src source.Source, outputPath string) error {
	cfg := syft.DefaultCreateSBOMConfig()
	// Syft's default Go cataloger uses go/packages, which invokes the Go toolchain.
	// Parse manifests directly so generation also works without Go on PATH.
	cfg.Packages.Golang.UsePackagesLib = false

	sbom, err := syft.CreateSBOM(ctx, src, cfg)
	if err != nil {
		return fmt.Errorf("catalog source directory: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	encoder, err := cyclonedxjson.NewFormatEncoderWithConfig(cyclonedxjson.DefaultEncoderConfig())
	if err != nil {
		return fmt.Errorf("create CycloneDX encoder: %w", err)
	}
	return writeSBOM(outputPath, func(writer io.Writer) error {
		return encoder.Encode(writer, *sbom)
	})
}

// writeSBOM keeps the previous output intact if encoding or saving fails.
func writeSBOM(outputPath string, encode func(io.Writer) error) error {
	output, err := os.CreateTemp(filepath.Dir(outputPath), ".sbom-*.json")
	if err != nil {
		return fmt.Errorf("create SBOM output: %w", err)
	}
	defer func() {
		_ = output.Close()
		_ = os.Remove(output.Name())
	}()

	if err := encode(output); err != nil {
		return fmt.Errorf("encode CycloneDX SBOM: %w", err)
	}
	if err := output.Close(); err != nil {
		return fmt.Errorf("close SBOM output: %w", err)
	}
	if err := os.Rename(output.Name(), outputPath); err != nil {
		return fmt.Errorf("save SBOM output: %w", err)
	}
	return nil
}
