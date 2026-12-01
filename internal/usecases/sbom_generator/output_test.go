package sbom_generator

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/anchore/syft/syft/source"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGenerateSourceWithoutResolverPreservesOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "bom.json")
	require.NoError(t, os.WriteFile(output, []byte("previous SBOM"), 0o644))
	// A description-only source cannot be cataloged: Syft has no files to resolve.
	src := source.FromDescription(source.Description{Metadata: source.DirectoryMetadata{}})
	err := generateFromSource(context.Background(), src, output)
	require.ErrorContains(t, err, "catalog source directory")
	assert.Contains(t, err.Error(), "no file resolver available")
	data, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, "previous SBOM", string(data))
}

func TestWriteSBOMEncodingFailurePreservesOutput(t *testing.T) {
	dir := t.TempDir()
	output := filepath.Join(dir, "bom.json")
	require.NoError(t, os.WriteFile(output, []byte("previous SBOM"), 0o644))
	encodingError := errors.New("encoding failed after partial output")
	err := writeSBOM(output, func(writer io.Writer) error {
		_, err := io.WriteString(writer, `{"bomFormat":`)
		require.NoError(t, err)
		return encodingError
	})
	require.ErrorIs(t, err, encodingError)
	assert.Contains(t, err.Error(), "encode CycloneDX SBOM")
	data, err := os.ReadFile(output)
	require.NoError(t, err)
	assert.Equal(t, "previous SBOM", string(data))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	assert.Equal(t, "bom.json", entries[0].Name())
}
