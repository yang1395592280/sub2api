package routes

import (
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/response"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

// RegisterUserRoutes 注册用户相关路由（需要认证）
func RegisterUserRoutes(
	v1 *gin.RouterGroup,
	h *handler.Handlers,
	jwtAuth middleware.JWTAuthMiddleware,
	auditLog middleware.AuditLogMiddleware,
	settingService *service.SettingService,
	panelRateLimiter *middleware.PanelRateLimiter,
) {
	// WebSocket endpoint for PC × Mobile Loomex Agent real-time sync.
	// Browser WebSocket API cannot set Authorization header directly, so bridge ?token=... into Bearer before jwtAuth.
	if h.LoomexAgent != nil {
		// Public endpoint returning cached latest Loomex Agent GitHub release & per-platform download URLs.
		v1.GET("/agent/latest-release", h.LoomexAgent.GetLatestRelease)
		// Public endpoint returning published daily AI briefings (for gateway-mode / unauthenticated clients).
		v1.GET("/agent/briefings/public", h.LoomexAgent.ListDailyBriefings)
		// Public Expo Updates Protocol v1 endpoints for Loomex Agent Mobile self-hosted OTA hot updates.
		v1.GET("/agent/mobile/ota/manifest", h.LoomexAgent.GetMobileOTAManifest)
		v1.GET("/agent/mobile/ota/assets/:runtimeVersion/:updateID/:assetKey", h.LoomexAgent.GetMobileOTAAsset)

		wsGroup := v1.Group("/agent")
		wsGroup.Use(func(c *gin.Context) {
			if c.GetHeader("Authorization") == "" {
				if tok := c.Query("token"); tok != "" {
					c.Request.Header.Set("Authorization", "Bearer "+tok)
				}
			}
			c.Next()
		})
		wsGroup.Use(gin.HandlerFunc(jwtAuth))
		wsGroup.Use(middleware.BackendModeUserGuard(settingService))
		wsGroup.GET("/ws", h.LoomexAgent.SyncWebSocket)
		if h.TokenRental != nil {
			wsGroup.GET("/rental/ws", h.TokenRental.NodeWebSocket)
			wsGroup.GET("/rental/stream", h.TokenRental.NodeEventStream)
			// 卖方节点数据面高频/流式回传接口：保留 JWT 鉴权，必须绕过 auditLog（避免 io.ReadAll 整包缓冲阻塞流式首字）与面板限流
			wsGroup.POST("/rental/node/sync", h.TokenRental.NodeSync)
			wsGroup.POST("/rental/node/heartbeat", h.TokenRental.NodeHeartbeat)
			wsGroup.POST("/rental/node/drain", h.TokenRental.NodeDrain)
			wsGroup.POST("/rental/tasks/:dispatch_id/ack", h.TokenRental.TaskAck)
			wsGroup.POST("/rental/tasks/:dispatch_id/stream", h.TokenRental.TaskStreamUpload)
			wsGroup.POST("/rental/tasks/:dispatch_id/error", h.TokenRental.TaskError)
		}
	}

	// Breakroom online Dou Dizhu (free multiplayer lobby & server-authoritative match hub).
	ddzGroup := v1.Group("/breakroom/ddz")
	ddzGroup.Use(func(c *gin.Context) {
		if c.GetHeader("Authorization") == "" {
			if tok := c.Query("token"); tok != "" {
				c.Request.Header.Set("Authorization", "Bearer "+tok)
			}
		}
		c.Next()
	})
	ddzGroup.Use(gin.HandlerFunc(jwtAuth))
	ddzGroup.Use(middleware.BackendModeUserGuard(settingService))
	ddzGroup.GET("/ws", handler.HandleBreakroomDDZWebSocket)
	ddzGroup.GET("/profile", handler.HandleBreakroomDDZProfile)

	authenticated := v1.Group("")
	authenticated.Use(gin.HandlerFunc(jwtAuth))
	authenticated.Use(middleware.BackendModeUserGuard(settingService))
	// 面板全局按用户限流：防止单个账号高频刷接口打爆数据库
	authenticated.Use(panelRateLimiter.Global())
	// 用户管理面变更类操作入审计（含 TOTP 启用/禁用、step-up 验证、密码修改等安全事件）
	authenticated.Use(gin.HandlerFunc(auditLog))
	{
		// 用户接口
		user := authenticated.Group("/user")
		{
			user.GET("/profile", h.User.GetProfile)
			if h.Checkin != nil {
				user.GET("/checkin", h.Checkin.Status)
				user.GET("/checkin/challenge", panelRateLimiter.Heavy(), h.Checkin.Challenge)
				user.POST("/checkin", panelRateLimiter.Heavy(), h.Checkin.Claim)
				user.POST("/checkin/lucky-bonus", panelRateLimiter.Heavy(), h.Checkin.Bonus)
				user.POST("/checkin/makeup", panelRateLimiter.Heavy(), h.Checkin.Makeup)
			}
			if h.LoomexAgent != nil {
				agent := authenticated.Group("/agent")
				{
					agent.POST("/session/register", h.LoomexAgent.RegisterSession)
					agent.POST("/heartbeat", h.LoomexAgent.Heartbeat)
					agent.POST("/offline", h.LoomexAgent.Offline)
					agent.GET("/devices", h.LoomexAgent.ListDevices)
					agent.PATCH("/devices/:device_id", h.LoomexAgent.RenameDevice)
					agent.DELETE("/devices/:device_id", h.LoomexAgent.DeleteDevice)
					agent.POST("/sync/snapshot", h.LoomexAgent.SyncPushSnapshot)
					agent.GET("/sync/devices", h.LoomexAgent.SyncListDevices)
					agent.POST("/sync/commands", h.LoomexAgent.SyncDispatchCommand)
					agent.GET("/sync/commands/poll", h.LoomexAgent.SyncPollCommands)
					agent.POST("/sync/signals", h.LoomexAgent.SyncDispatchSignal)
					agent.GET("/sync/signals/poll", h.LoomexAgent.SyncPollSignals)
					agent.POST("/sync/relay-ticket", h.LoomexAgent.SyncIssueRelayTicket)
					agent.POST("/sync/ui-resolved", h.LoomexAgent.SyncNotifyUIResolved)
					agent.POST("/sync/assets", h.LoomexAgent.SyncUploadPreviewAsset)
					agent.GET("/sync/assets/:asset_id", h.LoomexAgent.SyncGetPreviewAsset)
					agent.GET("/invite/summary", h.LoomexAgent.GetInviteSummary)
					agent.POST("/invite/activate", panelRateLimiter.Heavy(), h.LoomexAgent.ActivateInviteReward)
					agent.GET("/plugins/public", h.LoomexAgent.ListPublicCommunityPlugins)
					agent.GET("/plugins/mine", h.LoomexAgent.ListMyCommunityPlugins)
					agent.POST("/plugins/upload", panelRateLimiter.Heavy(), h.LoomexAgent.UploadCommunityPluginArchive)
					agent.POST("/plugins/register-git", panelRateLimiter.Heavy(), h.LoomexAgent.RegisterCommunityPluginGit)
					agent.GET("/plugins/:slug/download", h.LoomexAgent.DownloadCommunityPluginArchive)
					agent.DELETE("/plugins/:slug", h.LoomexAgent.UnlistMyCommunityPlugin)
					agent.POST("/plugins/:slug/report", panelRateLimiter.Heavy(), h.LoomexAgent.ReportCommunityPlugin)
					agent.GET("/briefings", h.LoomexAgent.ListDailyBriefings)
					agent.POST("/briefings/:id/read", h.LoomexAgent.MarkDailyBriefingRead)
					agent.POST("/briefings/read-all", h.LoomexAgent.MarkAllDailyBriefingsRead)
					if h.TokenRental != nil {
						rental := agent.Group("/rental")
						{
							rental.GET("/market", h.TokenRental.GetMarketOverview)
							rental.GET("/buyer/records", h.TokenRental.ListBuyerRecords)
							rental.GET("/seller/dashboard", h.TokenRental.GetSellerDashboard)
							rental.POST("/seller/accounts", h.TokenRental.UpsertSellerAccount)
							rental.POST("/seller/accounts/:id/toggle", h.TokenRental.ToggleSellerAccount)
							rental.DELETE("/seller/accounts/:id", h.TokenRental.DeleteSellerAccount)
							rental.POST("/seller/accounts/pause-all", h.TokenRental.PauseAllSellerAccounts)
							rental.POST("/seller/accounts/:id/probe", h.TokenRental.TriggerSellerAccountProbe)
							rental.POST("/seller/transfer", h.TokenRental.TransferRentalBalance)
							rental.GET("/seller/ledgers", h.TokenRental.ListSellerLedgers)
						}
					}
				}
				feedback := authenticated.Group("/feedback")
				{
					feedback.POST("", panelRateLimiter.Heavy(), h.LoomexAgent.SubmitFeedback)
					feedback.GET("", h.LoomexAgent.ListMyFeedbacks)
				}
			}
			if h.MCPOAuth != nil {
				user.GET("/mcp/config", h.MCPOAuth.ConnectionConfig)
				user.GET("/mcp/grants", h.MCPOAuth.ListGrants)
				user.DELETE("/mcp/grants/:id", h.MCPOAuth.RevokeGrant)
				user.GET("/mcp/authorize", h.MCPOAuth.Preview)
				user.POST("/mcp/authorize", h.MCPOAuth.Decide)
			}
			user.PUT("/password", h.User.ChangePassword)
			user.PUT("", h.User.UpdateProfile)
			user.GET("/aff", h.User.GetAffiliate)
			user.POST("/aff/transfer", h.User.TransferAffiliateQuota)
			user.POST("/account-bindings/email/send-code", h.User.SendEmailBindingCode)
			user.POST("/account-bindings/email", h.User.BindEmailIdentity)
			user.DELETE("/account-bindings/:provider", h.User.UnbindIdentity)
			user.POST("/auth-identities/bind/start", h.User.StartIdentityBinding)
			user.GET("/api-keys/:id/usage/daily", panelRateLimiter.Heavy(), h.Usage.GetMyAPIKeyDailyUsage)
			user.GET("/platform-quotas", h.User.GetMyPlatformQuotas)

			// 通知邮箱管理
			notifyEmail := user.Group("/notify-email")
			{
				notifyEmail.POST("/send-code", h.User.SendNotifyEmailCode)
				notifyEmail.POST("/verify", h.User.VerifyNotifyEmail)
				notifyEmail.PUT("/toggle", h.User.ToggleNotifyEmail)
				notifyEmail.DELETE("", h.User.RemoveNotifyEmail)
			}

			// TOTP 双因素认证
			totp := user.Group("/totp")
			{
				totp.GET("/status", h.Totp.GetStatus)
				totp.GET("/verification-method", h.Totp.GetVerificationMethod)
				totp.POST("/send-code", h.Totp.SendVerifyCode)
				totp.POST("/setup", h.Totp.InitiateSetup)
				totp.POST("/enable", h.Totp.Enable)
				totp.POST("/disable", h.Totp.Disable)
				// 敏感操作二次验证：授予当前会话一段时间的 step-up 权限
				totp.POST("/step-up", h.Totp.StepUp)
			}

			passkeys := user.Group("/passkeys")
			{
				passkeys.GET("", h.Passkey.List)
				passkeys.POST("/register/begin", h.Passkey.BeginRegistration)
				passkeys.POST("/register/finish", h.Passkey.FinishRegistration)
				passkeys.PATCH("/:id", h.Passkey.Rename)
				passkeys.DELETE("/:id", h.Passkey.Delete)
			}
		}

		// API Key管理
		keys := authenticated.Group("/keys")
		{
			keys.GET("", h.APIKey.List)
			keys.GET("/:id", h.APIKey.GetByID)
			keys.POST("", h.APIKey.Create)
			keys.PUT("/:id", h.APIKey.Update)
			keys.DELETE("", h.APIKey.DeleteLoomexAgentKeys)
			keys.DELETE("/:id", h.APIKey.Delete)
		}

		// 用户可用分组（非管理员接口）
		groups := authenticated.Group("/groups")
		{
			groups.GET("/available", h.APIKey.GetAvailableGroups)
			groups.GET("/rates", h.APIKey.GetUserGroupRates)
		}

		// 用户可用渠道（非管理员接口）
		channels := authenticated.Group("/channels")
		{
			channels.GET("/available", h.AvailableChannel.List)
		}

		// 使用记录（聚合统计属重查询，叠加更严格的按用户限流）
		usage := authenticated.Group("/usage")
		usage.Use(panelRateLimiter.Heavy())
		{
			usage.GET("", h.Usage.List)
			usage.GET("/errors", h.Usage.ListErrors)
			usage.GET("/errors/:id", h.Usage.GetErrorDetail)
			usage.GET("/:id", h.Usage.GetByID)
			usage.GET("/stats", h.Usage.Stats)
			// User dashboard endpoints
			usage.GET("/dashboard/stats", h.Usage.DashboardStats)
			usage.GET("/dashboard/trend", h.Usage.DashboardTrend)
			usage.GET("/dashboard/models", h.Usage.DashboardModels)
			usage.GET("/dashboard/snapshot-v2", h.Usage.DashboardSnapshotV2)
			usage.POST("/dashboard/api-keys-usage", h.Usage.DashboardAPIKeysUsage)
		}

		// 公告（用户可见）
		announcements := authenticated.Group("/announcements")
		{
			announcements.GET("", h.Announcement.List)
			announcements.POST("/:id/read", h.Announcement.MarkRead)
		}

		// 卡密兑换
		redeem := authenticated.Group("/redeem")
		{
			redeem.POST("", h.Redeem.Redeem)
			redeem.GET("/history", h.Redeem.GetHistory)
		}

		// 用户订阅
		subscriptions := authenticated.Group("/subscriptions")
		{
			subscriptions.GET("", h.Subscription.List)
			subscriptions.GET("/active", h.Subscription.GetActive)
			subscriptions.GET("/progress", h.Subscription.GetProgress)
			subscriptions.GET("/summary", h.Subscription.GetSummary)
		}

		// 渠道监控（用户只读）
		monitors := authenticated.Group("/channel-monitors")
		{
			monitors.GET("", h.ChannelMonitor.List)
			monitors.GET("/:id/status", h.ChannelMonitor.GetStatus)
		}

		zenxiangLiyu := authenticated.Group("/zenxiang-liyu")
		zenxiangLiyu.Use(zenxiangLiyuFeatureGuard(settingService))
		{
			zenxiangLiyu.GET("/status", h.ZenxiangLiyu.GetStatus)
			zenxiangLiyu.POST("/play", h.ZenxiangLiyu.Play)
			zenxiangLiyu.POST("/records/:id/lucky-coin", h.ZenxiangLiyu.PlayLuckyCoin)
			zenxiangLiyu.POST("/records/:id/guess-size", h.ZenxiangLiyu.PlayGuessSize)
			zenxiangLiyu.GET("/records", h.ZenxiangLiyu.ListRecords)
			zenxiangLiyu.GET("/daily-summary", h.ZenxiangLiyu.GetDailySummary)
		}
		// V2 passive views require feature on + mode=v2.
		monitorV2 := authenticated.Group("/channel-monitor-v2")
		monitorV2.Use(panelRateLimiter.Heavy())
		monitorV2.Use(channelMonitorModeV2Guard(settingService))
		{
			monitorV2.GET("/dimensions", h.ChannelMonitorV2.Dimensions)
			monitorV2.GET("/snapshot", h.ChannelMonitorV2.Snapshot)
			monitorV2.GET("/models", h.ChannelMonitorV2.Models)
			monitorV2.GET("/matrix", h.ChannelMonitorV2.Matrix)
			monitorV2.GET("/errors", h.ChannelMonitorV2.Errors)
			monitorV2.GET("/users", h.ChannelMonitorV2.Users)
		}

		game := authenticated.Group("/game/size-bet")
		{
			game.GET("/current", h.SizeBet.GetCurrent)
			game.POST("/bet", h.SizeBet.PlaceBet)
			game.GET("/history", h.SizeBet.GetHistory)
			game.GET("/rounds", h.SizeBet.ListRecentRounds)
			game.GET("/stats/overview", h.SizeBet.GetStatsOverview)
			game.GET("/stats/users", h.SizeBet.ListStatsUsers)
			game.GET("/leaderboard", h.SizeBet.GetLeaderboard)
			game.GET("/leaderboard/balance", h.SizeBet.GetBalanceLeaderboard)
			game.GET("/rules", h.SizeBet.GetRules)
		}

		gameCenter := authenticated.Group("/game-center")
		{
			gameCenter.GET("/overview", h.GameCenter.GetOverview)
			gameCenter.POST("/claims/:batchKey", h.GameCenter.ClaimPoints)
			gameCenter.POST("/exchange/balance-to-points", h.GameCenter.ExchangeBalanceToPoints)
			gameCenter.POST("/exchange/points-to-balance", h.GameCenter.ExchangePointsToBalance)
			gameCenter.GET("/ledger", h.GameCenter.GetLedger)
			gameCenter.GET("/leaderboard", h.GameCenter.GetPointsLeaderboard)
			gameCenter.GET("/users/:id/ledger", h.GameCenter.GetUserLedger)
			gameCenter.GET("/catalog", h.GameCenter.GetCatalog)
		}
	}
}

func zenxiangLiyuFeatureGuard(settings *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !settings.CustomFeatureEnabled(c.Request.Context(), service.SettingKeyZenxiangLiyuEnabled) {
			if c.Request.Method == "GET" && c.FullPath() == "/api/v1/zenxiang-liyu/status" {
				response.Success(c, gin.H{"visible": false})
			} else {
				response.NotFound(c, "Feature disabled")
			}
			c.Abort()
			return
		}
		c.Next()
	}
}
