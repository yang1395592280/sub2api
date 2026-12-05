package service

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"testing"

	"github.com/stretchr/testify/require"
)

func buildTestTarGz(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range entries {
		hdr := &tar.Header{
			Name: name,
			Mode: 0o644,
			Size: int64(len(body)),
		}
		require.NoError(t, tw.WriteHeader(hdr))
		_, err := tw.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, tw.Close())
	require.NoError(t, gz.Close())
	return buf.Bytes()
}

func buildTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range entries {
		w, err := zw.Create(name)
		require.NoError(t, err)
		_, err = w.Write([]byte(body))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	return buf.Bytes()
}

func TestInspectCommunityArchive_TarGzAndZipAndSecurity(t *testing.T) {
	l1Tar := buildTestTarGz(t, map[string]string{
		"sql-helper/loomex-plugin.json": `{"id":"sql-helper","name":"SQL 助手","version":"1.2.0","description":"慢查询诊断","category":"database"}`,
		"sql-helper/skills/sql/SKILL.md": "# SQL Skill",
	})
	res, err := InspectAndValidateCommunityArchive(l1Tar)
	require.NoError(t, err)
	require.Equal(t, "tar.gz", res.ArchiveFormat)
	require.Equal(t, "L1", res.Tier)
	require.False(t, res.HasExecutableCode)
	require.Equal(t, "sql-helper", res.ManifestID)
	require.Len(t, res.SHA256, 64)

	l3Zip := buildTestZip(t, map[string]string{
		"loomex-plugin.json": `{"id":"feishu-bot","name":"飞书机器人","version":"0.1.0","service":{"entry":"dist/service.mjs"},"panel":{"title":"飞书"},"permissions":["network","process"]}`,
		"dist/service.mjs":   "console.log('ok');",
	})
	res3, err := InspectAndValidateCommunityArchive(l3Zip)
	require.NoError(t, err)
	require.Equal(t, "zip", res3.ArchiveFormat)
	require.Equal(t, "L3", res3.Tier)
	require.True(t, res3.HasExecutableCode)
	require.True(t, res3.HasService)
	require.True(t, res3.HasPanel)

	// Path traversal rejected
	badTraversal := buildTestTarGz(t, map[string]string{
		"../evil.txt": "pwn",
	})
	_, err = InspectAndValidateCommunityArchive(badTraversal)
	require.ErrorIs(t, err, ErrCommunityPluginArchiveUnsafe)

	// Forbidden native binary rejected
	badBin := buildTestZip(t, map[string]string{
		"loomex-plugin.json": `{"id":"bad","name":"Bad"}`,
		"payload.exe":        "MZ",
	})
	_, err = InspectAndValidateCommunityArchive(badBin)
	require.ErrorIs(t, err, ErrCommunityPluginArchiveUnsafe)
}
