package report

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cadeusept/dependency-validator/internal/entities"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, assert.AnError }

func TestWriteErrors(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"json", "text"} {
		assert.ErrorIs(t, Write(failingWriter{}, format, entities.ValidationReport{}), assert.AnError)
	}
	var output bytes.Buffer
	assert.ErrorContains(t, Write(&output, "xml", entities.ValidationReport{}), "unsupported report format")
	assert.Empty(t, output.String())
}

func TestSaveEncodingFailurePreservesReport(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "report.txt")
	require.NoError(t, os.WriteFile(path, []byte("previous report"), 0o644))
	assert.ErrorContains(t, Save(path, "xml", entities.ValidationReport{}), "encode report")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "previous report", string(data))
	files, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, files, 1)
}

func TestWriteReports(t *testing.T) {
	t.Parallel()
	result := entities.ValidationReport{
		SBOM:    "bom.json",
		Summary: entities.ReportSummary{Total: 4, UpToDate: 1, Outdated: 1, Skipped: 1, Errors: 1},
		Dependencies: []entities.DependencyResult{
			{Name: "current", CurrentVersion: "v2.0.0", LatestVersion: "v2.0.0", Status: entities.StatusUpToDate},
			{Name: "old", CurrentVersion: "v1.0.0", LatestVersion: "v2.0.0", Status: entities.StatusOutdated},
			{Name: "absent", Status: entities.StatusSkipped},
			{Name: "broken", CurrentVersion: "v1.0.0", Status: entities.StatusError, Error: "no valid semver tags found"},
		},
	}
	for _, format := range []string{"json", "text"} {
		t.Run(format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "report")
			require.NoError(t, Save(path, format, result))
			data, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.NotContains(t, string(data), "\x1b[")
			if format == "json" {
				var decoded entities.ValidationReport
				require.NoError(t, json.Unmarshal(data, &decoded))
				assert.Equal(t, result, decoded)
			} else {
				assert.Equal(t, "Found SBoM file: bom.json\n"+
					"Checking current...\nUp-to-date: v2.0.0\n"+
					"Checking old...\nOutdated: using v1.0.0, latest is v2.0.0\n"+
					"Checking absent...\nNot found in SBOM. Skipping.\n"+
					"Checking broken...\nFailed to get latest version: no valid semver tags found\n"+
					"\nThe following dependencies are outdated:\n - old (current: v1.0.0 → latest: v2.0.0)\n"+
					"\nSome dependencies could not be checked.\n"+
					"\nSummary: 4 total, 1 up to date, 1 outdated, 1 skipped, 1 errors\n", string(data))
			}
		})
	}
}

func TestWriteSuccessfulReport(t *testing.T) {
	t.Parallel()
	var text bytes.Buffer
	require.NoError(t, Write(&text, "text", entities.ValidationReport{}))
	assert.Contains(t, text.String(), "All dependencies are up to date.")
}

func TestSaveFilesystemErrors(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	assert.ErrorContains(t, Save(filepath.Join(dir, "missing", "report"), "json", entities.ValidationReport{}), "create report output")
	assert.ErrorContains(t, Save(dir, "json", entities.ValidationReport{}), "save report output")
	files, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, files)
}
