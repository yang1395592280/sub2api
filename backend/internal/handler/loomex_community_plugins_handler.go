package handler

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
)

// ListPublicCommunityPlugins returns published community plugins for the Loomex Agent public marketplace.
// GET /api/v1/agent/plugins/public
func (h *LoomexAgentHandler) ListPublicCommunityPlugins(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	items, total, err := h.agentService.ListPublicCommunityPlugins(c.Request.Context(), service.CommunityPluginListFilter{
		Keyword:  c.Query("keyword"),
		Category: c.Query("category"),
		Tier:     c.Query("tier"),
		Sort:     c.DefaultQuery("sort", "popular"),
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{
		"items":     items,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// ListMyCommunityPlugins lists plugins published by the current authenticated user.
// GET /api/v1/agent/plugins/mine
func (h *LoomexAgentHandler) ListMyCommunityPlugins(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	items, err := h.agentService.ListMyCommunityPlugins(c.Request.Context(), subject.UserID)
	if err != nil {
		response.ErrorFrom(c, err)
		return
	}
	response.Success(c, gin.H{"items": items})
}

// UploadCommunityPluginArchive accepts a multipart .tar.gz or .zip plugin package and publishes it directly.
// POST /api/v1/agent/plugins/upload
func (h *LoomexAgentHandler) UploadCommunityPluginArchive(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	fileHeader, err := c.FormFile("file")
	if err != nil {
		response.BadRequest(c, "请上传 .tar.gz 或 .zip 插件压缩包 (field: file)")
		return
	}
	if fileHeader.Size <= 0 || fileHeader.Size > 10*1024*1024 {
		response.BadRequest(c, "插件包大小须在 1B ~ 10MB 之间")
		return
	}
	f, err := fileHeader.Open()
	if err != nil {
		response.BadRequest(c, "无法读取上传的插件包")
		return
	}
	defer func() { _ = f.Close() }()
	data, err := io.ReadAll(io.LimitReader(f, 10*1024*1024+1))
	if err != nil {
		response.BadRequest(c, "读取插件包失败")
		return
	}

	var tags []string
	if rawTags := strings.TrimSpace(c.PostForm("tags")); rawTags != "" {
		for _, part := range strings.Split(rawTags, ",") {
			if t := strings.TrimSpace(part); t != "" {
				tags = append(tags, t)
			}
		}
	}

	plugin, err := h.agentService.PublishCommunityPluginArchive(c.Request.Context(), subject.UserID, service.CommunityPluginPublishArchiveRequest{
		Slug:        c.PostForm("slug"),
		Name:        c.PostForm("name"),
		Description: c.PostForm("description"),
		Category:    c.PostForm("category"),
		Version:     c.PostForm("version"),
		Tags:        tags,
		Filename:    fileHeader.Filename,
		ArchiveData: data,
	})
	if err != nil {
		handleCommunityPluginError(c, err)
		return
	}
	response.Success(c, plugin)
}

// RegisterCommunityPluginGit publishes or updates a Git-hosted plugin in the public community marketplace.
// POST /api/v1/agent/plugins/register-git
func (h *LoomexAgentHandler) RegisterCommunityPluginGit(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req service.CommunityPluginPublishGitRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "Invalid git plugin payload")
		return
	}
	plugin, err := h.agentService.PublishCommunityPluginGit(c.Request.Context(), subject.UserID, req)
	if err != nil {
		handleCommunityPluginError(c, err)
		return
	}
	response.Success(c, plugin)
}

// DownloadCommunityPluginArchive streams the hosted plugin archive and increments download count.
// GET /api/v1/agent/plugins/:slug/download
func (h *LoomexAgentHandler) DownloadCommunityPluginArchive(c *gin.Context) {
	slug := strings.TrimSpace(c.Param("slug"))
	plugin, err := h.agentService.ResolveCommunityPluginDownload(c.Request.Context(), slug)
	if err != nil {
		handleCommunityPluginError(c, err)
		return
	}
	ext := "tar.gz"
	contentType := "application/gzip"
	if plugin.ArchiveFormat == "zip" {
		ext = "zip"
		contentType = "application/zip"
	}
	c.Header("X-Plugin-Sha256", plugin.ArchiveSHA256)
	c.Header("X-Plugin-Format", plugin.ArchiveFormat)
	c.Header("X-Plugin-Version", plugin.LatestVersion)
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-%s.%s"`, plugin.Slug, plugin.LatestVersion, ext))
	c.Header("Content-Type", contentType)
	c.File(plugin.ArchivePath)
}

// UnlistMyCommunityPlugin lets the plugin author unlist their own plugin.
// DELETE /api/v1/agent/plugins/:slug
func (h *LoomexAgentHandler) UnlistMyCommunityPlugin(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	if err := h.agentService.UnlistMyCommunityPlugin(c.Request.Context(), c.Param("slug"), subject.UserID); err != nil {
		handleCommunityPluginError(c, err)
		return
	}
	response.Success(c, gin.H{"unlisted": true})
}

// ReportCommunityPlugin records a user abuse/bug report for administrator review.
// POST /api/v1/agent/plugins/:slug/report
func (h *LoomexAgentHandler) ReportCommunityPlugin(c *gin.Context) {
	subject, ok := middleware.GetAuthSubjectFromContext(c)
	if !ok {
		response.Unauthorized(c, "User not authenticated")
		return
	}
	var req struct {
		Reason string `json:"reason"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "请填写举报原因")
		return
	}
	if err := h.agentService.ReportCommunityPlugin(c.Request.Context(), c.Param("slug"), subject.UserID, req.Reason); err != nil {
		handleCommunityPluginError(c, err)
		return
	}
	response.Success(c, gin.H{"reported": true})
}

func handleCommunityPluginError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrCommunityPluginNotFound):
		response.NotFound(c, err.Error())
	case errors.Is(err, service.ErrCommunityPluginForbidden), errors.Is(err, service.ErrCommunityPluginBanned):
		response.Error(c, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrCommunityPluginRateLimited):
		response.Error(c, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrCommunityPluginInvalid), errors.Is(err, service.ErrCommunityPluginArchiveUnsafe):
		response.BadRequest(c, err.Error())
	default:
		response.ErrorFrom(c, err)
	}
}
