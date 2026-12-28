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

func TestParseLoomexAgentMobileReleasePayloadClassifiesAndroidAndIOS(t *testing.T) {
	raw := []byte(`{
		"tag_name": "v1.0.0",
		"name": "Loomex Agent Mobile v1.0.0",
		"body": "- 支持 Android APK 与 iOS IPA（需自签）",
		"html_url": "https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/tag/v1.0.0",
		"published_at": "2026-12-18T02:15:00Z",
		"assets": [
			{"name": "latest.json", "size": 1200, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/download/v1.0.0/latest.json"},
			{"name": "SHA256SUMS.txt", "size": 210, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/download/v1.0.0/SHA256SUMS.txt"},
			{"name": "Loomex-Agent-Mobile-1.0.0-android-universal.apk", "size": 50588454, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/download/v1.0.0/Loomex-Agent-Mobile-1.0.0-android-universal.apk"},
			{"name": "Loomex-Agent-Mobile-1.0.0-ios-arm64.ipa", "size": 15189820, "browser_download_url": "https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/download/v1.0.0/Loomex-Agent-Mobile-1.0.0-ios-arm64.ipa"}
		]
	}`)

	rel, err := parseLoomexAgentReleasePayloadForRepo(raw, LoomexAgentMobileReleaseRepo, "Loomex Agent Mobile")
	require.NoError(t, err)
	require.Equal(t, LoomexAgentMobileReleaseRepo, rel.Repo)
	require.Equal(t, "v1.0.0", rel.TagName)
	require.Equal(t, "1.0.0", rel.Version)
	require.Equal(t, "https://github.com/yang1395592280/loomex-agent-mobile-releases/releases/download/v1.0.0/SHA256SUMS.txt", rel.ChecksumsURL)
	require.Len(t, rel.Assets, 2)

	byName := map[string]LoomexAgentReleaseAsset{}
	for _, a := range rel.Assets {
		byName[a.Name] = a
	}
	require.Equal(t, "android", byName["Loomex-Agent-Mobile-1.0.0-android-universal.apk"].Platform)
	require.Equal(t, "apk", byName["Loomex-Agent-Mobile-1.0.0-android-universal.apk"].Format)
	require.Equal(t, "ios", byName["Loomex-Agent-Mobile-1.0.0-ios-arm64.ipa"].Platform)
	require.Equal(t, "ipa", byName["Loomex-Agent-Mobile-1.0.0-ios-arm64.ipa"].Format)
}

func TestParseLoomexAgentReleasePayloadSupportsR2AndSkipsSignatureAsset(t *testing.T) {
	t.Setenv("LOOMEX_RELEASE_PUBLIC_BASE_URL", "https://dl.nextyear.uk")
	raw := []byte(`{
		"tag_name": "v0.1.116",
		"name": "Loomex Agent v0.1.116",
		"body": "- 切到 R2 主源",
		"html_url": "https://github.com/yang1395592280/loomex-agent-releases/releases/tag/v0.1.116",
		"published_at": "2026-12-28T05:13:34Z",
		"assets": [
			{"name": "SHA256SUMS.txt", "size": 829, "browser_download_url": "https://dl.nextyear.uk/desktop/v0.1.116/SHA256SUMS.txt"},
			{"name": "SHA256SUMS.txt.sig", "size": 89, "browser_download_url": "https://dl.nextyear.uk/desktop/v0.1.116/SHA256SUMS.txt.sig"},
			{"name": "Loomex-Agent-0.1.116-macos-arm64.dmg", "size": 145600000, "browser_download_url": "https://dl.nextyear.uk/desktop/v0.1.116/Loomex-Agent-0.1.116-macos-arm64.dmg"},
			{"name": "Loomex-Agent-0.1.116-windows-x64-setup.exe", "size": 41000000, "browser_download_url": "https://dl.loomex.cfd/desktop/v0.1.116/Loomex-Agent-0.1.116-windows-x64-setup.exe"},
			{"name": "evil.exe", "size": 123, "browser_download_url": "https://evil.example.com/desktop/v0.1.116/evil.exe"}
		]
	}`)

	rel, err := parseLoomexAgentReleasePayload(raw)
	require.NoError(t, err)
	require.Equal(t, "https://dl.nextyear.uk/desktop/v0.1.116/SHA256SUMS.txt", rel.ChecksumsURL)
	require.Len(t, rel.Assets, 2)
	require.Equal(t, "https://dl.nextyear.uk/desktop/v0.1.116/Loomex-Agent-0.1.116-macos-arm64.dmg", rel.Assets[0].DownloadURL)
	require.Equal(t, "https://dl.loomex.cfd/desktop/v0.1.116/Loomex-Agent-0.1.116-windows-x64-setup.exe", rel.Assets[1].DownloadURL)
}
