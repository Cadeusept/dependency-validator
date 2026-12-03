// Package report renders dependency validation results as JSON or plain text.
package report

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Cadeusept/dependency-validator/internal/entities"
)

// Write emits a complete report, with no progress logs or ANSI color codes.
func Write(w io.Writer, format string, result entities.ValidationReport) error {
	switch format {
	case "json":
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		return encoder.Encode(result)
	case "text":
		var text bytes.Buffer
		_, _ = fmt.Fprintf(&text, "Found SBoM file: %s\n", result.SBOM)
		for _, dep := range result.Dependencies {
			_, _ = fmt.Fprintf(&text, "Checking %s...\n", dep.Name)
			switch dep.Status {
			case entities.StatusSkipped:
				_, _ = fmt.Fprintln(&text, "Not found in SBOM. Skipping.")
			case entities.StatusError:
				_, _ = fmt.Fprintf(&text, "Failed to get latest version: %s\n", dep.Error)
			case entities.StatusUpToDate:
				_, _ = fmt.Fprintf(&text, "Up-to-date: %s\n", dep.CurrentVersion)
			case entities.StatusOutdated:
				_, _ = fmt.Fprintf(&text, "Outdated: using %s, latest is %s\n", dep.CurrentVersion, dep.LatestVersion)
			}
		}
		if result.Summary.Outdated > 0 {
			_, _ = fmt.Fprintln(&text, "\nThe following dependencies are outdated:")
			for _, dep := range result.Dependencies {
				if dep.Status == entities.StatusOutdated {
					_, _ = fmt.Fprintf(&text, " - %s (current: %s → latest: %s)\n", dep.Name, dep.CurrentVersion, dep.LatestVersion)
				}
			}
		}
		if result.Summary.Errors > 0 {
			_, _ = fmt.Fprintln(&text, "\nSome dependencies could not be checked.")
		} else if result.Summary.Outdated == 0 {
			_, _ = fmt.Fprintln(&text, "\nAll dependencies are up to date.")
		}
		_, _ = fmt.Fprintf(&text, "\nSummary: %d total, %d up to date, %d outdated, %d skipped, %d errors\n",
			result.Summary.Total, result.Summary.UpToDate, result.Summary.Outdated, result.Summary.Skipped, result.Summary.Errors)
		_, err := text.WriteTo(w)
		return err
	default:
		return fmt.Errorf("unsupported report format %q: use text or json", format)
	}
}

// Save replaces an existing report only after the new report is fully written.
func Save(path, format string, result entities.ValidationReport) error {
	output, err := os.CreateTemp(filepath.Dir(path), ".dependency-report-*")
	if err != nil {
		return fmt.Errorf("create report output: %w", err)
	}
	defer func() {
		_ = output.Close()
		_ = os.Remove(output.Name())
	}()
	if err := Write(output, format, result); err != nil {
		return fmt.Errorf("encode report: %w", err)
	}
	if err := output.Close(); err != nil {
		return fmt.Errorf("close report output: %w", err)
	}
	if err := os.Rename(output.Name(), path); err != nil {
		return fmt.Errorf("save report output: %w", err)
	}
	return nil
}
