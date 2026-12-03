package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Cadeusept/dependency-validator/internal"
	"github.com/Cadeusept/dependency-validator/internal/entities"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.yaml.in/yaml/v3"
)

func writeCLIFile(t *testing.T, name, contents string) {
	t.Helper()
	require.NoError(t, os.WriteFile(name, []byte(contents), 0o644))
}

func TestRunFlags(t *testing.T) {
	for _, tc := range []struct {
		name    string
		args    []string
		code    int
		message string
	}{
		{"help", []string{"--help"}, 0, "-gen-sbom"},
		{"short_help", []string{"-h"}, 0, "-gen-sbom"},
		{"unknown_flag", []string{"--unknown"}, 2, "flag provided but not defined"},
		{"invalid_boolean", []string{"--gen-sbom=invalid"}, 2, "invalid boolean value"},
		{"unexpected_argument", []string{"project"}, 1, "Unexpected argument: project"},
		{"generation_with_argument", []string{"--gen-sbom", "project"}, 1, "Unexpected argument: project"},
		{"invalid_format", []string{"--format", "xml"}, 2, "Unsupported report format"},
		{"empty_format", []string{"--format="}, 2, "Unsupported report format"},
		{"missing_format", []string{"--format"}, 2, "flag needs an argument"},
		{"missing_out", []string{"--out"}, 2, "flag needs an argument"},
		{"missing_o", []string{"-o"}, 2, "flag needs an argument"},
		{"generation_with_format", []string{"--gen-sbom", "--format", "json"}, 2, "cannot be combined with --gen-sbom"},
		{"generation_with_default_format", []string{"--gen-sbom", "--format", "text"}, 2, "cannot be combined with --gen-sbom"},
		{"generation_with_out", []string{"--gen-sbom", "--out", "report.json"}, 2, "cannot be combined with --gen-sbom"},
		{"generation_with_o", []string{"--gen-sbom", "-o", "report.txt"}, 2, "cannot be combined with --gen-sbom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Chdir(dir)
			var stdout, stderr bytes.Buffer
			assert.Equal(t, tc.code, run(tc.args, &stdout, &stderr))
			assert.Empty(t, stdout.String())
			assert.Contains(t, stderr.String(), tc.message)
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestRunGenerateSBOM(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GOPROXY", "off")
	// Generation must not read the validation configuration, even if it is invalid.
	writeCLIFile(t, ".dependency-validator-config.yaml", "repos: [")
	writeCLIFile(t, "go.mod", "module example.com/app\n\ngo 1.22\n\nrequire github.com/stretchr/testify v1.11.1\n")
	writeCLIFile(t, "bom.json", "previous output")
	var stdout, stderr bytes.Buffer
	require.Equal(t, 0, run([]string{"--gen-sbom"}, &stdout, &stderr), stderr.String())
	assert.Equal(t, "Generated SBoM file: bom.json\n", stdout.String())
	assert.Empty(t, stderr.String())
	data, err := os.ReadFile("bom.json")
	require.NoError(t, err)
	var sbom entities.SBOM
	require.NoError(t, json.Unmarshal(data, &sbom))
	assert.Equal(t, "CycloneDX", sbom.BomFormat)
	versions := make(map[string]string)
	for _, component := range sbom.Components {
		versions[component.Name] = component.Version
	}
	assert.Equal(t, "v1.11.1", versions["github.com/stretchr/testify"])
}

func TestRunGenerationFailure(t *testing.T) {
	t.Chdir(t.TempDir())
	require.NoError(t, os.Mkdir("bom.json", 0o755))
	var stdout, stderr bytes.Buffer
	assert.Equal(t, 1, run([]string{"--gen-sbom"}, &stdout, &stderr))
	assert.Empty(t, stdout.String())
	assert.Contains(t, stderr.String(), "Failed to generate SBoM: save SBOM output")
	info, err := os.Stat("bom.json")
	require.NoError(t, err)
	assert.True(t, info.IsDir())
	temps, err := filepath.Glob(".sbom-*.json")
	require.NoError(t, err)
	assert.Empty(t, temps)
}

func TestRunValidationFailures(t *testing.T) {
	for _, tc := range []struct {
		name    string
		files   map[string]string
		message string
	}{
		{"missing_config", nil, "Failed to load .dependency-validator-config.yaml"},
		{"invalid_config", map[string]string{".dependency-validator-config.yaml": "repos: ["}, "Failed to load .dependency-validator-config.yaml"},
		{"missing_sbom", map[string]string{".dependency-validator-config.yaml": "repos: []"}, "Error detecting SBoM"},
		{"invalid_json", map[string]string{".dependency-validator-config.yaml": "repos: []", "bom.json": "{"}, "Failed to parse SBoM: failed to parse SBOM"},
		{"unsupported_format", map[string]string{".dependency-validator-config.yaml": "repos: []", "bom.json": `{"bomFormat":"SPDX"}`}, "Failed to parse SBoM: unsupported SBOM format"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			for name, contents := range tc.files {
				writeCLIFile(t, name, contents)
			}
			var stdout, stderr bytes.Buffer
			assert.Equal(t, 1, run(nil, &stdout, &stderr))
			assert.Contains(t, stderr.String(), tc.message)
			assert.NotContains(t, stdout.String(), "All dependencies are up to date")
		})
	}
}

func TestRunValidation(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "test"}, {"tag", "v1.0.0"}, {"tag", "v2.0.0"}} {
		cmd := exec.Command("git", append([]string{"-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
	}
	for _, tc := range []struct {
		name    string
		version string
		code    int
		message string
	}{
		{"up_to_date", "v2.0.0", 0, "All dependencies are up to date."},
		{"outdated", "v1.0.0", 1, " - example.com/lib (current: v1.0.0 → latest: v2.0.0)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			config, err := yaml.Marshal(internal.Config{Repos: []entities.Repo{{Name: "example.com/lib", RepoURL: repo}}})
			require.NoError(t, err)
			writeCLIFile(t, ".dependency-validator-config.yaml", string(config))
			bom, err := json.Marshal(entities.SBOM{BomFormat: "CycloneDX", Components: []entities.Component{{Type: "library", Name: "example.com/lib", Version: tc.version}}})
			require.NoError(t, err)
			writeCLIFile(t, "bom.json", string(bom))
			var stdout, stderr bytes.Buffer
			assert.Equal(t, tc.code, run(nil, &stdout, &stderr))
			assert.Contains(t, stdout.String(), "Found SBoM file: bom.json")
			assert.Contains(t, stdout.String(), tc.message)
			assert.Empty(t, stderr.String())
		})
	}
}

func setupReportCLI(t *testing.T, repos []entities.Repo, components []entities.Component) {
	t.Helper()
	t.Chdir(t.TempDir())
	config, err := yaml.Marshal(internal.Config{Repos: repos})
	require.NoError(t, err)
	writeCLIFile(t, ".dependency-validator-config.yaml", string(config))
	bom, err := json.Marshal(entities.SBOM{BomFormat: "CycloneDX", Components: components})
	require.NoError(t, err)
	writeCLIFile(t, "bom.json", string(bom))
}

func TestRunReports(t *testing.T) {
	repo := t.TempDir()
	for _, args := range [][]string{{"init"}, {"-c", "commit.gpgsign=false", "commit", "--allow-empty", "-m", "test"}, {"tag", "v2.0.0"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = repo
		cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_AUTHOR_NAME=test", "GIT_AUTHOR_EMAIL=test@example.com", "GIT_COMMITTER_NAME=test", "GIT_COMMITTER_EMAIL=test@example.com")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
	}
	repos := []entities.Repo{
		{Name: "current", RepoURL: repo, Token: "secret-must-not-be-in-report"},
		{Name: "old", RepoURL: repo},
		{Name: "missing", RepoURL: repo},
		{Name: "broken", RepoURL: filepath.Join(t.TempDir(), "no-repo")},
	}
	components := []entities.Component{
		{Type: "library", Name: "current", Version: "v2.0.0"},
		{Type: "library", Name: "old", Version: "v1.0.0"},
		{Type: "library", Name: "broken", Version: "v1.0.0"},
		{Type: "library", Name: "unconfigured", Version: "v1.0.0"},
	}
	for _, format := range []string{"text", "json"} {
		for _, outFlag := range []string{"", "-o", "--out"} {
			t.Run(format+outFlag, func(t *testing.T) {
				setupReportCLI(t, repos, components)
				args := []string{"--format", format}
				if outFlag != "" {
					// An existing report is replaced rather than appended to.
					writeCLIFile(t, "report."+format, "previous report")
					args = append(args, outFlag, "report."+format)
				}
				var stdout, stderr bytes.Buffer
				require.Equal(t, 1, run(args, &stdout, &stderr))
				assert.Empty(t, stderr.String())
				data := stdout.Bytes()
				if outFlag != "" {
					assert.Empty(t, stdout.String())
					var err error
					data, err = os.ReadFile("report." + format)
					require.NoError(t, err)
				}
				assert.NotContains(t, string(data), "\x1b[")
				assert.NotContains(t, string(data), "secret-must-not-be-in-report")
				assert.NotContains(t, string(data), "unconfigured")
				if format == "json" {
					var result entities.ValidationReport
					require.NoError(t, json.Unmarshal(data, &result))
					assert.Equal(t, "bom.json", result.SBOM)
					assert.Equal(t, entities.ReportSummary{Total: 4, UpToDate: 1, Outdated: 1, Skipped: 1, Errors: 1}, result.Summary)
					require.Len(t, result.Dependencies, 4)
					assert.Equal(t, entities.DependencyResult{Name: "current", CurrentVersion: "v2.0.0", LatestVersion: "v2.0.0", Type: "library", Status: entities.StatusUpToDate}, result.Dependencies[0])
					assert.Equal(t, entities.StatusOutdated, result.Dependencies[1].Status)
					assert.Equal(t, entities.DependencyResult{Name: "missing", Status: entities.StatusSkipped}, result.Dependencies[2])
					assert.Equal(t, entities.StatusError, result.Dependencies[3].Status)
					assert.NotEmpty(t, result.Dependencies[3].Error)
				} else {
					assert.Contains(t, string(data), "Up-to-date: v2.0.0")
					assert.Contains(t, string(data), "old (current: v1.0.0 → latest: v2.0.0)")
					assert.Contains(t, string(data), "Not found in SBOM. Skipping.")
					assert.Contains(t, string(data), "Failed to get latest version:")
					assert.Contains(t, string(data), "Summary: 4 total, 1 up to date, 1 outdated, 1 skipped, 1 errors")
					assert.NotContains(t, string(data), "All dependencies are up to date.")
				}
			})
		}
	}
}

func TestRunEmptyReport(t *testing.T) {
	for _, args := range [][]string{{"--format", "json"}, {"-o", "report.txt"}} {
		t.Run(args[0], func(t *testing.T) {
			setupReportCLI(t, nil, nil)
			var stdout, stderr bytes.Buffer
			require.Equal(t, 0, run(args, &stdout, &stderr), stderr.String())
			assert.Empty(t, stderr.String())
			if args[0] == "--format" {
				var result entities.ValidationReport
				require.NoError(t, json.Unmarshal(stdout.Bytes(), &result))
				assert.Equal(t, entities.ReportSummary{}, result.Summary)
				assert.NotNil(t, result.Dependencies)
				assert.Empty(t, result.Dependencies)
			} else {
				assert.Empty(t, stdout.String())
				data, err := os.ReadFile("report.txt")
				require.NoError(t, err)
				assert.Contains(t, string(data), "All dependencies are up to date.")
			}
		})
	}
}

func TestRunReportWriteFailure(t *testing.T) {
	setupReportCLI(t, nil, nil)
	for _, path := range []string{"missing/report.json", "directory"} {
		t.Run(path, func(t *testing.T) {
			require.NoError(t, os.MkdirAll("directory", 0o755))
			var stdout, stderr bytes.Buffer
			assert.Equal(t, 1, run([]string{"--format", "json", "--out", path}, &stdout, &stderr))
			assert.Empty(t, stdout.String())
			assert.Contains(t, stderr.String(), "Failed to write report:")
			temps, err := filepath.Glob(".dependency-report-*")
			require.NoError(t, err)
			assert.Empty(t, temps)
		})
	}
	var stderr bytes.Buffer
	assert.Equal(t, 1, run([]string{"--format", "json"}, failingReportWriter{}, &stderr))
	assert.Contains(t, stderr.String(), "Failed to write report:")
}

type failingReportWriter struct{}

func (failingReportWriter) Write([]byte) (int, error) { return 0, assert.AnError }

func TestRunReportLookupFailure(t *testing.T) {
	setupReportCLI(t, []entities.Repo{{Name: "broken", RepoURL: filepath.Join(t.TempDir(), "missing")}}, []entities.Component{{Type: "library", Name: "broken", Version: "v1.0.0"}})
	var stdout, stderr bytes.Buffer
	assert.Equal(t, 1, run([]string{"--format", "json"}, &stdout, &stderr))
	var result entities.ValidationReport
	require.NoError(t, json.Unmarshal(stdout.Bytes(), &result))
	assert.Equal(t, 1, result.Summary.Errors)
	assert.Zero(t, result.Summary.Outdated)
	assert.Empty(t, stderr.String())
}
