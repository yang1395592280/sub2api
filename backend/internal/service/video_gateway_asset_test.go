package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

type stubVideoRefStorage struct {
	savedKey string
	savedCT  string
	savedLen int
	outURL   string
}

func (s *stubVideoRefStorage) Save(_ context.Context, key, contentType string, data []byte) (string, error) {
	s.savedKey = key
	s.savedCT = contentType
	s.savedLen = len(data)
	return s.outURL, nil
}

// 1x1 valid PNG bytes
var testTinyPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a,
	0x00, 0x00, 0x00, 0x0d, 0x49, 0x48, 0x44, 0x52,
	0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4,
	0x89, 0x00, 0x00, 0x00, 0x0a, 0x49, 0x44, 0x41,
	0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00,
	0x00, 0x00, 0x00, 0x49, 0x45, 0x4e, 0x44, 0xae,
	0x42, 0x60, 0x82,
}

func TestStoreVideoReferenceImage_PrefersImageStorageAndFallsBackToLocalFiles(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "https://www.loomex.lol/v1/videos/assets", nil)
	c.Request.Host = "www.loomex.lol"

	// 1. S3/R2 ImageStorage enabled -> uses ImageStorage
	stub := &stubVideoRefStorage{outURL: "https://cdn.loomex.lol/images/video-refs/mock.png"}
	uploader := NewImageResultUploader(stub, "images/", 16<<20, nil)
	svc := &OpenAIGatewayService{
		cfg: &config.Config{Pricing: config.PricingConfig{DataDir: t.TempDir()}},
	}
	svc.SetImageStorageResolver(func() (*ImageResultUploader, bool) {
		return uploader, true
	})

	u, kind, ct, err := svc.StoreVideoReferenceImage(context.Background(), c, testTinyPNG, "image/png")
	require.NoError(t, err)
	require.Equal(t, "https://cdn.loomex.lol/images/video-refs/mock.png", u)
	require.Equal(t, "image_storage", kind)
	require.Equal(t, "image/png", ct)
	require.True(t, strings.HasPrefix(stub.savedKey, "images/video-refs/"))
	require.True(t, strings.HasSuffix(stub.savedKey, ".png"))

	// 2. ImageStorage disabled -> falls back to built-in /v1/images/files/:id
	svc.SetImageStorageResolver(func() (*ImageResultUploader, bool) {
		return nil, false
	})
	u2, kind2, ct2, err := svc.StoreVideoReferenceImage(context.Background(), c, testTinyPNG, "")
	require.NoError(t, err)
	require.Equal(t, "local_files", kind2)
	require.Equal(t, "image/png", ct2)
	require.True(t, strings.HasPrefix(u2, "https://www.loomex.lol/v1/images/files/"))
	fileID := strings.TrimPrefix(u2, "https://www.loomex.lol/v1/images/files/")
	storedBytes, storedCT, err := svc.GetStoredImageFile(fileID)
	require.NoError(t, err)
	require.Equal(t, "image/png", storedCT)
	require.Equal(t, testTinyPNG, storedBytes)

	// 3. Rejects non-image data
	_, _, _, err = svc.StoreVideoReferenceImage(context.Background(), c, []byte("<html>not an image</html>"), "image/png")
	require.Error(t, err)
}

func TestOffloadGenericVideoDataURLs_RewritesInlineDataPreservingSchema(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "https://www.loomex.lol/v1/videos", nil)
	c.Request.Host = "www.loomex.lol"

	stub := &stubVideoRefStorage{outURL: "https://cdn.loomex.lol/images/video-refs/ref.png"}
	uploader := NewImageResultUploader(stub, "images/", 16<<20, nil)
	svc := &OpenAIGatewayService{
		cfg: &config.Config{Pricing: config.PricingConfig{DataDir: t.TempDir()}},
	}
	svc.SetImageStorageResolver(func() (*ImageResultUploader, bool) {
		return uploader, true
	})

	dataURI := "data:image/png;base64," + base64.StdEncoding.EncodeToString(testTinyPNG)
	body := []byte(`{
		"model": "特价seedance-2.0-720p",
		"prompt": "kitten cooking",
		"reference_images": [
			{"image_url": "` + dataURI + `"},
			{"image_url": "https://existing.example.com/keep.jpg"}
		],
		"first_frame": {"image_url": "` + dataURI + `"}
	}`)

	rewritten, err := svc.offloadGenericVideoDataURLs(context.Background(), c, body)
	require.NoError(t, err)
	require.Equal(t, "https://cdn.loomex.lol/images/video-refs/ref.png", gjson.GetBytes(rewritten, "reference_images.0.image_url").String())
	require.Equal(t, "https://existing.example.com/keep.jpg", gjson.GetBytes(rewritten, "reference_images.1.image_url").String())
	require.Equal(t, "https://cdn.loomex.lol/images/video-refs/ref.png", gjson.GetBytes(rewritten, "first_frame.image_url").String())
	require.False(t, bytes.Contains(rewritten, []byte("data:image/")))
}
