package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	FeedbackStatusPending   = "pending"
	FeedbackStatusReviewing = "reviewing"
	FeedbackStatusResolved  = "resolved"
	FeedbackStatusClosed    = "closed"

	feedbackImagesMarkerPrefix = "\n\n<!--LOOMEX_FEEDBACK_IMAGES:"
	feedbackImagesMarkerSuffix = "-->"
	feedbackMaxImages          = 4
	feedbackMaxSingleImageLen  = 700_000
)

var (
	ErrFeedbackInvalidContent = errors.New("反馈内容需在 5 到 2000 字之间（或附带问题截图）")
	ErrFeedbackInvalidImages  = errors.New("最多上传 4 张有效图片（PNG/JPG/WebP/GIF），单张压缩后不超过 500KB")
	ErrFeedbackInvalidStatus  = errors.New("无效的反馈状态")
)

type UserFeedback struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"user_id"`
	UserEmail  string     `json:"user_email,omitempty"`
	Username   string     `json:"username,omitempty"`
	Source     string     `json:"source"`
	Category   string     `json:"category"`
	Content    string     `json:"content"`
	Images     []string   `json:"images,omitempty"`
	AppVersion string     `json:"app_version"`
	OSInfo     string     `json:"os_info"`
	Status     string     `json:"status"`
	AdminReply string     `json:"admin_reply"`
	RepliedBy  *int64     `json:"replied_by,omitempty"`
	RepliedAt  *time.Time `json:"replied_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

type FeedbackListFilter struct {
	Status   string
	Category string
	Keyword  string
	Page     int
	PageSize int
}

type CreateFeedbackInput struct {
	Source     string
	Category   string
	Content    string
	Images     []string
	AppVersion string
	OSInfo     string
}

type FeedbackRepository interface {
	Create(ctx context.Context, item *UserFeedback) (*UserFeedback, error)
	ListByUser(ctx context.Context, userID int64, page, pageSize int) ([]UserFeedback, int64, error)
	ListAll(ctx context.Context, filter FeedbackListFilter) ([]UserFeedback, int64, error)
	UpdateAdminReply(ctx context.Context, id int64, status, adminReply string, repliedBy int64) (*UserFeedback, error)
}

type FeedbackService struct {
	repo FeedbackRepository
}

func NewFeedbackService(repo FeedbackRepository) *FeedbackService {
	return &FeedbackService{repo: repo}
}

func normalizeFeedbackCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "bug", "suggestion", "billing", "other":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "suggestion"
	}
}

func normalizeFeedbackSource(source string) string {
	s := strings.TrimSpace(source)
	if s == "" {
		return "loomex-agent"
	}
	if len(s) > 32 {
		return s[:32]
	}
	return s
}

func isValidFeedbackStatus(status string) bool {
	switch status {
	case FeedbackStatusPending, FeedbackStatusReviewing, FeedbackStatusResolved, FeedbackStatusClosed:
		return true
	default:
		return false
	}
}

func sanitizeFeedbackImages(raw []string) ([]string, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	if len(raw) > feedbackMaxImages {
		return nil, ErrFeedbackInvalidImages
	}
	out := make([]string, 0, len(raw))
	for _, entry := range raw {
		trimmed := strings.TrimSpace(entry)
		if trimmed == "" {
			continue
		}
		if len(trimmed) > feedbackMaxSingleImageLen {
			return nil, ErrFeedbackInvalidImages
		}
		lower := strings.ToLower(trimmed)
		if !(strings.HasPrefix(lower, "data:image/png;base64,") ||
			strings.HasPrefix(lower, "data:image/jpeg;base64,") ||
			strings.HasPrefix(lower, "data:image/jpg;base64,") ||
			strings.HasPrefix(lower, "data:image/webp;base64,") ||
			strings.HasPrefix(lower, "data:image/gif;base64,")) {
			return nil, ErrFeedbackInvalidImages
		}
		out = append(out, trimmed)
	}
	return out, nil
}

// encodeFeedbackContentWithImages packs validated image data URLs into the TEXT content column
// so existing PostgreSQL tables support feedback screenshots without schema migration breakage.
func encodeFeedbackContentWithImages(text string, images []string) string {
	if len(images) == 0 {
		return text
	}
	raw, err := json.Marshal(images)
	if err != nil {
		return text
	}
	return text + feedbackImagesMarkerPrefix + string(raw) + feedbackImagesMarkerSuffix
}

func decodeFeedbackContentWithImages(rawContent string) (string, []string) {
	idx := strings.LastIndex(rawContent, feedbackImagesMarkerPrefix)
	if idx < 0 || !strings.HasSuffix(rawContent, feedbackImagesMarkerSuffix) {
		return rawContent, nil
	}
	payloadStart := idx + len(feedbackImagesMarkerPrefix)
	payloadEnd := len(rawContent) - len(feedbackImagesMarkerSuffix)
	if payloadEnd <= payloadStart {
		return rawContent, nil
	}
	var imgs []string
	if err := json.Unmarshal([]byte(rawContent[payloadStart:payloadEnd]), &imgs); err != nil {
		return rawContent, nil
	}
	cleanText := rawContent[:idx]
	return cleanText, imgs
}

func hydrateFeedbackItem(item *UserFeedback) *UserFeedback {
	if item == nil {
		return nil
	}
	cleanText, imgs := decodeFeedbackContentWithImages(item.Content)
	item.Content = cleanText
	if len(imgs) > 0 {
		item.Images = imgs
	}
	return item
}

func hydrateFeedbackSlice(items []UserFeedback) []UserFeedback {
	for i := range items {
		hydrateFeedbackItem(&items[i])
	}
	return items
}

func (s *FeedbackService) Submit(ctx context.Context, userID int64, input CreateFeedbackInput) (*UserFeedback, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("feedback service not initialized")
	}
	images, err := sanitizeFeedbackImages(input.Images)
	if err != nil {
		return nil, err
	}
	content := strings.TrimSpace(input.Content)
	runeCount := len([]rune(content))
	if runeCount > 2000 || (runeCount < 5 && len(images) == 0) {
		return nil, ErrFeedbackInvalidContent
	}
	if content == "" && len(images) > 0 {
		content = "（见附图反馈）"
	}
	appVersion := strings.TrimSpace(input.AppVersion)
	if len(appVersion) > 32 {
		appVersion = appVersion[:32]
	}
	osInfo := strings.TrimSpace(input.OSInfo)
	if len(osInfo) > 128 {
		osInfo = osInfo[:128]
	}
	item := &UserFeedback{
		UserID:     userID,
		Source:     normalizeFeedbackSource(input.Source),
		Category:   normalizeFeedbackCategory(input.Category),
		Content:    encodeFeedbackContentWithImages(content, images),
		AppVersion: appVersion,
		OSInfo:     osInfo,
		Status:     FeedbackStatusPending,
	}
	created, err := s.repo.Create(ctx, item)
	if err != nil {
		return nil, err
	}
	return hydrateFeedbackItem(created), nil
}

func (s *FeedbackService) ListMyFeedbacks(ctx context.Context, userID int64, page, pageSize int) ([]UserFeedback, int64, error) {
	if s == nil || s.repo == nil {
		return []UserFeedback{}, 0, nil
	}
	items, total, err := s.repo.ListByUser(ctx, userID, page, pageSize)
	if err != nil {
		return nil, 0, err
	}
	return hydrateFeedbackSlice(items), total, nil
}

func (s *FeedbackService) ListAllFeedbacks(ctx context.Context, filter FeedbackListFilter) ([]UserFeedback, int64, error) {
	if s == nil || s.repo == nil {
		return []UserFeedback{}, 0, nil
	}
	items, total, err := s.repo.ListAll(ctx, filter)
	if err != nil {
		return nil, 0, err
	}
	return hydrateFeedbackSlice(items), total, nil
}

func (s *FeedbackService) Reply(ctx context.Context, id int64, status, adminReply string, adminUserID int64) (*UserFeedback, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("feedback service not initialized")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status == "" {
		status = FeedbackStatusResolved
	}
	if !isValidFeedbackStatus(status) {
		return nil, ErrFeedbackInvalidStatus
	}
	reply := strings.TrimSpace(adminReply)
	if len([]rune(reply)) > 2000 {
		return nil, fmt.Errorf("回复内容不能超过 2000 字")
	}
	updated, err := s.repo.UpdateAdminReply(ctx, id, status, reply, adminUserID)
	if err != nil {
		return nil, err
	}
	return hydrateFeedbackItem(updated), nil
}
