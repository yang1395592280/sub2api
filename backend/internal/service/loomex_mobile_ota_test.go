package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func buildTestOTAZip(t *testing.T, files map[string][]byte) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create zip entry %s: %v", name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("write zip entry %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip: %v", err)
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	return raw, hex.EncodeToString(sum[:])
}

func base64URLSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestMobileOTAManifestAndAssetServing(t *testing.T) {
	iosBundle := []byte("hermes-ios-bytecode-v1.0.2")
	iconAsset := []byte("fake-png-bytes-12345")
	zipBytes, zipSHA := buildTestOTAZip(t, map[string][]byte{
		"_expo/static/js/ios/entry-abc.hbc": iosBundle,
		"assets/iconhash123":                iconAsset,
	})

	iosUpdateID := "11111111-2222-4333-8444-555555555555"
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ota-r1.0/ota-manifest.json":
			manifest := MobileOTASourceManifest{
				SchemaVersion:   1,
				ID:              iosUpdateID,
				CreatedAt:       "2026-12-18T11:30:00.000Z",
				RuntimeVersion:  "1.0",
				AppVersion:      "1.0.2",
				OTAVersion:      "1.0.2+ota.1",
				Notes:           "修复发现新版本按钮样式",
				BundleZipURL:    srv.URL + "/ota-r1.0/ota-bundle-11111111.zip",
				BundleZipSHA256: zipSHA,
				ExpoConfig: map[string]any{
					"name":    "Loomex Agent",
					"slug":    "loomex-agent-mobile",
					"version": "1.0.2",
				},
				Platforms: map[string]MobileOTAPlatformBundle{
					"ios": {
						ID: iosUpdateID,
						LaunchAsset: MobileOTASourceAsset{
							Hash:        base64URLSHA256(iosBundle),
							Key:         "iosbundlekey",
							ContentType: "application/javascript",
							Path:        "_expo/static/js/ios/entry-abc.hbc",
						},
						Assets: []MobileOTASourceAsset{
							{
								Hash:          base64URLSHA256(iconAsset),
								Key:           "iconhash123",
								ContentType:   "image/png",
								FileExtension: "png",
								Path:          "assets/iconhash123",
							},
						},
					},
				},
			}
			_ = json.NewEncoder(w).Encode(manifest)
		case "/ota-r1.0/ota-bundle-11111111.zip":
			w.Header().Set("Content-Type", "application/zip")
			_, _ = w.Write(zipBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := &LoomexAgentService{}
	st := svc.mobileOTAState()
	st.httpClient = srv.Client()
	st.manifestURLBuilder = func(rv string) string {
		return srv.URL + "/ota-r" + rv + "/ota-manifest.json"
	}
	st.allowedZipURLVerify = func(rawURL string) bool {
		return strings.HasPrefix(rawURL, srv.URL+"/")
	}

	ctx := context.Background()

	// 1. Fresh client gets manifest with rewritten sub2api asset URLs.
	res, err := svc.GetMobileOTAManifest(ctx, "ios", "1.0", "", "https://www.loomex.lol", false)
	if err != nil {
		t.Fatalf("GetMobileOTAManifest failed: %v", err)
	}
	if res.NoUpdateAvailable || res.Manifest == nil {
		t.Fatalf("expected manifest, got NoUpdateAvailable=%v", res.NoUpdateAvailable)
	}
	if res.Manifest.ID != iosUpdateID {
		t.Fatalf("unexpected manifest id: %s", res.Manifest.ID)
	}
	wantLaunchURL := "https://www.loomex.lol/api/v1/agent/mobile/ota/assets/1.0/" + iosUpdateID + "/iosbundlekey"
	if res.Manifest.LaunchAsset.URL != wantLaunchURL {
		t.Fatalf("unexpected launchAsset.url: got %s want %s", res.Manifest.LaunchAsset.URL, wantLaunchURL)
	}
	if len(res.Manifest.Assets) != 1 || res.Manifest.Assets[0].FileExtension != ".png" {
		t.Fatalf("unexpected assets: %+v", res.Manifest.Assets)
	}
	if res.Manifest.Metadata["appVersion"] != "1.0.2" {
		t.Fatalf("expected appVersion metadata 1.0.2, got %q", res.Manifest.Metadata["appVersion"])
	}

	// 2. Multipart encoding produces valid RFC 2046 multipart/mixed with manifest + extensions parts.
	mpBody, mpCT, err := BuildExpoUpdatesMultipartManifest(res.ManifestJSON)
	if err != nil {
		t.Fatalf("BuildExpoUpdatesMultipartManifest failed: %v", err)
	}
	mediaType, params, err := mime.ParseMediaType(mpCT)
	if err != nil || mediaType != "multipart/mixed" || params["boundary"] == "" {
		t.Fatalf("unexpected multipart content-type: %q err=%v", mpCT, err)
	}
	mr := multipart.NewReader(bytes.NewReader(mpBody), params["boundary"])
	partNames := map[string]bool{}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("read multipart part: %v", err)
		}
		_, dispParams, _ := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		partNames[dispParams["name"]] = true
		_, _ = io.ReadAll(part)
	}
	if !partNames["manifest"] || !partNames["extensions"] {
		t.Fatalf("expected manifest and extensions parts, got %+v", partNames)
	}

	// 3. Same updateID returns NoUpdateAvailable.
	sameRes, err := svc.GetMobileOTAManifest(ctx, "ios", "1.0", iosUpdateID, "https://www.loomex.lol", false)
	if err != nil || !sameRes.NoUpdateAvailable {
		t.Fatalf("expected NoUpdateAvailable for matching updateID, got res=%+v err=%v", sameRes, err)
	}

	// 4. Unknown runtimeVersion (404 upstream) returns NoUpdateAvailable without error.
	missingRes, err := svc.GetMobileOTAManifest(ctx, "ios", "9.9", "", "https://www.loomex.lol", false)
	if err != nil || !missingRes.NoUpdateAvailable {
		t.Fatalf("expected NoUpdateAvailable for 404 runtimeVersion, got res=%+v err=%v", missingRes, err)
	}

	// 5. Asset fetch extracts & verifies SHA-256 hash from zip.
	bundleAsset, err := svc.GetMobileOTAAsset(ctx, "1.0", iosUpdateID, "iosbundlekey")
	if err != nil {
		t.Fatalf("GetMobileOTAAsset launchAsset failed: %v", err)
	}
	if !bytes.Equal(bundleAsset.Data, iosBundle) || bundleAsset.ContentType != "application/javascript" {
		t.Fatalf("unexpected launchAsset payload: ct=%s len=%d", bundleAsset.ContentType, len(bundleAsset.Data))
	}

	pngAsset, err := svc.GetMobileOTAAsset(ctx, "1.0", iosUpdateID, "iconhash123")
	if err != nil {
		t.Fatalf("GetMobileOTAAsset png failed: %v", err)
	}
	if !bytes.Equal(pngAsset.Data, iconAsset) || pngAsset.ContentType != "image/png" {
		t.Fatalf("unexpected png payload: ct=%s len=%d", pngAsset.ContentType, len(pngAsset.Data))
	}

	// 6. Invalid platform / traversal runtimeVersion rejected.
	if _, err := svc.GetMobileOTAManifest(ctx, "windows", "1.0", "", "https://www.loomex.lol", false); err == nil {
		t.Fatalf("expected error for unsupported platform")
	}
	if _, err := svc.GetMobileOTAManifest(ctx, "ios", "../evil", "", "https://www.loomex.lol", false); err == nil {
		t.Fatalf("expected error for invalid runtimeVersion")
	}
}
