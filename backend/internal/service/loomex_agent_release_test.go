package service

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestParseLoomexAgentReleasePayloadClassifiesAllPlatforms(t *testing.T) {
	raw := []byte(`{
		"tag_name": "v0.1.39",
		"name": "Loomex Agent v0.1.39",
		"body": "- 新增 AI 战报",
		"html_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/tag/v0.1.39",
		"published_at": "2026-12-05T16:01:04Z",
		"assets": [
			{"name": "latest.json", "size": 2516, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/latest.json"},
			{"name": "SHA256SUMS.txt", "size": 614, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/SHA256SUMS.txt"},
			{"name": "Loomex-Agent-0.1.39-macos-arm64.dmg", "size": 120742584, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/Loomex-Agent-0.1.39-macos-arm64.dmg"},
			{"name": "Loomex-Agent-0.1.39-macos-arm64.zip", "size": 88931880, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/Loomex-Agent-0.1.39-macos-arm64.zip"},
			{"name": "Loomex-Agent-0.1.39-macos-x64.dmg", "size": 124374188, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/Loomex-Agent-0.1.39-macos-x64.dmg"},
			{"name": "Loomex-Agent-0.1.39-macos-x64.zip", "size": 91723211, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/Loomex-Agent-0.1.39-macos-x64.zip"},
			{"name": "Loomex-Agent-0.1.39-windows-x64-setup.exe", "size": 38623602, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/Loomex-Agent-0.1.39-windows-x64-setup.exe"},
			{"name": "Loomex-Agent-0.1.39-linux-amd64.deb", "size": 72436742, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/Loomex-Agent-0.1.39-linux-amd64.deb"}
		]
	}`)

	rel, err := parseLoomexAgentReleasePayload(raw)
	require.NoError(t, err)
	require.Equal(t, "v0.1.39", rel.TagName)
	require.Equal(t, "0.1.39", rel.Version)
	require.Equal(t, "https://github.com/yang1395592280/loomex-agent-releases/releases/download/v0.1.39/SHA256SUMS.txt", rel.ChecksumsURL)
	require.Len(t, rel.Assets, 6)

	byName := map[string]LoomexAgentReleaseAsset{}
	for _, a := range rel.Assets {
		byName[a.Name] = a
	}
	require.Equal(t, "macos-arm64", byName["Loomex-Agent-0.1.39-macos-arm64.dmg"].Platform)
	require.Equal(t, "dmg", byName["Loomex-Agent-0.1.39-macos-arm64.dmg"].Format)
	require.Equal(t, "macos-arm64", byName["Loomex-Agent-0.1.39-macos-arm64.zip"].Platform)
	require.Equal(t, "zip", byName["Loomex-Agent-0.1.39-macos-arm64.zip"].Format)
	require.Equal(t, "macos-x64", byName["Loomex-Agent-0.1.39-macos-x64.dmg"].Platform)
	require.Equal(t, "windows-x64", byName["Loomex-Agent-0.1.39-windows-x64-setup.exe"].Platform)
	require.Equal(t, "exe", byName["Loomex-Agent-0.1.39-windows-x64-setup.exe"].Format)
	require.Equal(t, "linux-amd64", byName["Loomex-Agent-0.1.39-linux-amd64.deb"].Platform)
	require.Equal(t, "deb", byName["Loomex-Agent-0.1.39-linux-amd64.deb"].Format)
}
