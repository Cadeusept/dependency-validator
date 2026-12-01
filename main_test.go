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
