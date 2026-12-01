package sbom_generator_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/Cadeusept/dependency-validator/internal/entities"
	"github.com/Cadeusept/dependency-validator/internal/usecases/dependency_validator"
	"github.com/Cadeusept/dependency-validator/internal/usecases/sbom_generator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateWithoutExternalTools(t *testing.T) {
	// Neither Syft, Git, Go, nor any package manager is available to the scanner.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("GOPROXY", "off")
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte(`module example.com/app

go 1.22

require github.com/stretchr/testify v1.11.1
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "package-lock.json"), []byte(`{
  "name": "example-app",
  "version": "1.0.0",
  "lockfileVersion": 3,
  "packages": {
    "": {"name": "example-app", "version": "1.0.0"},
    "node_modules/lodash": {"version": "4.17.21"}
  }
}`), 0o644))
	output := filepath.Join(dir, "bom.json")
	require.NoError(t, os.WriteFile(output, []byte("previous SBOM"), 0o644))

	require.NoError(t, sbom_generator.Generate(context.Background(), dir, output))

	data, err := os.ReadFile(output)
	require.NoError(t, err)
	var sbom entities.SBOM
	require.NoError(t, json.Unmarshal(data, &sbom))
	assert.Equal(t, "CycloneDX", sbom.BomFormat)
	assert.NotEmpty(t, sbom.SpecVersion)
	require.NotEmpty(t, sbom.Metadata.Tools.Components)
	assert.Equal(t, "syft", sbom.Metadata.Tools.Components[0].Name)

	// The generated file must work with the validator's existing parser.
	validator := dependency_validator.NewUsecase(nil)
	require.NoError(t, validator.ParseSBOM(output))
	deps, err := validator.GetSBOMDependencies()
	require.NoError(t, err)
	assert.Equal(t, "v1.11.1", deps["github.com/stretchr/testify"].Version)
	assert.Equal(t, "4.17.21", deps["lodash"].Version)
	temps, err := filepath.Glob(filepath.Join(dir, ".sbom-*.json"))
	require.NoError(t, err)
	assert.Empty(t, temps)
}

func TestGenerateInvalidSourcePreservesOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "bom.json")
	require.NoError(t, os.WriteFile(output, []byte("previous SBOM"), 0o644))
	for _, source := range []string{filepath.Join(dir, "missing"), output} {
		err := sbom_generator.Generate(context.Background(), source, output)
		require.ErrorContains(t, err, "open source directory")
		data, err := os.ReadFile(output)
		require.NoError(t, err)
		assert.Equal(t, "previous SBOM", string(data))
	}
}

func TestGenerateOutputErrorCleansUp(t *testing.T) {
	dir := t.TempDir()
	// Replacing a directory with a file must fail without leaving a partial SBOM.
	output := filepath.Join(dir, "bom.json")
	require.NoError(t, os.Mkdir(output, 0o755))
	err := sbom_generator.Generate(context.Background(), dir, output)
	require.ErrorContains(t, err, "save SBOM output")
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "bom.json", entries[0].Name())
	assert.True(t, entries[0].IsDir())
}

func TestGenerateCanceledContextPreservesOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "bom.json")
	require.NoError(t, os.WriteFile(output, []byte("previous SBOM"), 0o644))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, sbom_generator.Generate(ctx, dir, output), context.Canceled)
	data, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, "previous SBOM", string(data))
}

func TestGenerateMissingOutputDirectory(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "missing", "bom.json")
	err := sbom_generator.Generate(context.Background(), dir, output)
	require.ErrorContains(t, err, "create SBOM output")
	_, err = os.Stat(filepath.Dir(output))
	assert.True(t, os.IsNotExist(err))
}

func TestGenerateRelativeSourceThroughSymlinkStaysWithinProject(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	require.NoError(t, os.Mkdir(project, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"), []byte("module example.com/outside\n\ngo 1.22\n\nrequire example.com/outside-only v9.9.9\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(project, "go.mod"), []byte("module example.com/inside\n\ngo 1.22\n\nrequire example.com/inside-only v1.2.3\n"), 0o644))
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(root, alias); err != nil {
		t.Skipf("directory symlinks are unavailable: %v", err)
	}
	t.Chdir(filepath.Join(alias, "project"))
	t.Setenv("PATH", t.TempDir())
	output := filepath.Join(project, "bom.json")
	require.NoError(t, sbom_generator.Generate(context.Background(), ".", output))
	validator := dependency_validator.NewUsecase(nil)
	require.NoError(t, validator.ParseSBOM(output))
	deps, err := validator.GetSBOMDependencies()
	require.NoError(t, err)
	assert.Equal(t, "v1.2.3", deps["example.com/inside-only"].Version)
	assert.NotContains(t, deps, "example.com/outside-only")
}

func TestGenerateDeletedWorkingDirectoryPreservesOutput(t *testing.T) {
	for _, relative := range []bool{false, true} {
		name := "absolute_source"
		message := "catalog source directory"
		if relative {
			name = "relative_source"
			message = "resolve source directory"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			source := filepath.Join(dir, "source")
			cwd := filepath.Join(dir, "working")
			require.NoError(t, os.Mkdir(source, 0o755))
			require.NoError(t, os.Mkdir(cwd, 0o755))
			output := filepath.Join(dir, "bom.json")
			require.NoError(t, os.WriteFile(output, []byte("previous SBOM"), 0o644))
			t.Chdir(cwd)
			if err := os.Remove(cwd); err != nil {
				t.Skip("filesystem does not allow removing the current working directory")
			}
			if _, err := os.Getwd(); err == nil {
				t.Skip("operating system still resolves a deleted working directory")
			}
			if relative {
				source = "."
			}
			err := sbom_generator.Generate(context.Background(), source, output)
			require.ErrorContains(t, err, message)
			data, err := os.ReadFile(output)
			require.NoError(t, err)
			assert.Equal(t, "previous SBOM", string(data))
		})
	}
}
