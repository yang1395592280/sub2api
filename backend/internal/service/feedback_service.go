package service

import (
	"context"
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
)

var (
	ErrFeedbackInvalidContent = errors.New("反馈内容需在 5 到 2000 字之间")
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

func (s *FeedbackService) Submit(ctx context.Context, userID int64, input CreateFeedbackInput) (*UserFeedback, error) {
	if s == nil || s.repo == nil {
		return nil, fmt.Errorf("feedback service not initialized")
	}
	content := strings.TrimSpace(input.Content)
	runeCount := len([]rune(content))
	if runeCount < 5 || runeCount > 2000 {
		return nil, ErrFeedbackInvalidContent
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
		Content:    content,
		AppVersion: appVersion,
		OSInfo:     osInfo,
		Status:     FeedbackStatusPending,
	}
	return s.repo.Create(ctx, item)
}

func (s *FeedbackService) ListMyFeedbacks(ctx context.Context, userID int64, page, pageSize int) ([]UserFeedback, int64, error) {
	if s == nil || s.repo == nil {
		return []UserFeedback{}, 0, nil
	}
	return s.repo.ListByUser(ctx, userID, page, pageSize)
}

func (s *FeedbackService) ListAllFeedbacks(ctx context.Context, filter FeedbackListFilter) ([]UserFeedback, int64, error) {
	if s == nil || s.repo == nil {
		return []UserFeedback{}, 0, nil
	}
	return s.repo.ListAll(ctx, filter)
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
	return s.repo.UpdateAdminReply(ctx, id, status, reply, adminUserID)
}
