package router

import (
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	sharederr "github.com/TokenDanceLab/AgentHub/pkg/errcode"

	"github.com/TokenDanceLab/AgentHub/server/internal/cache"
	"github.com/TokenDanceLab/AgentHub/server/internal/config"
	"github.com/TokenDanceLab/AgentHub/server/internal/errcode"
	"github.com/TokenDanceLab/AgentHub/server/internal/handler"
	"github.com/TokenDanceLab/AgentHub/server/internal/middleware"
	"github.com/TokenDanceLab/AgentHub/pkg/reqlog"
)

// uploadMultipartHeadroom is added on top of Upload.MaxSize for the
// attachments upload body limit: multipart framing, the hash/original_name
// form fields and boundary markers sit on top of the raw file bytes, so a
// file at exactly MaxSize would exceed a body limit of exactly MaxSize.
const uploadMultipartHeadroom int64 = 1 << 20 // 1 MiB

func pairedHandler(device *handler.DeviceHandler) *handler.EdgeEnrollmentHandler {
	if device == nil {
		return nil
	}
	return device.Paired
}

func legacyCallbackMiddleware(device *handler.DeviceHandler) gin.HandlerFunc {
	if h := pairedHandler(device); h != nil {
		return h.LegacyCallback
	}
	return func(c *gin.Context) { c.Next() }
}

func setupPairedEdgeRoutes(r *gin.Engine, auth *middleware.AuthMiddleware, cacheClient *cache.Client, h *handler.EdgeEnrollmentHandler, agent *handler.AgentHandler) {
	if h == nil {
		return
	}
	body := middleware.BodyLimit(config.DefaultRequestBodyLimit)
	timeout := middleware.Timeout(config.DefaultRequestTimeout)
	limit := func(scope string, n int, user bool) gin.HandlerFunc {
		return middleware.RateLimit(cacheClient, n, time.Minute, func(c *gin.Context) string {
			key := scope + ":" + c.ClientIP()
			if user {
				key += ":" + c.GetString("user_id")
			}
			return key
		})
	}
	enroll := r.Group("/edge/enrollments", body, timeout)
	enroll.POST("/start", limit("edge-enroll-start", 6, false), h.Start)
	enroll.POST("/exchange", limit("edge-enroll-exchange", 60, false), h.Exchange)
	web := r.Group("/web", body, timeout, auth.Handler(), auth.RequireHubSession())
	web.POST("/edge-enrollments/preview", limit("edge-enroll-confirm", 12, true), h.Preview)
	web.POST("/edge-enrollments/confirm", limit("edge-enroll-confirm", 12, true), h.Confirm)
	web.POST("/edge-devices/:device_id/revoke", h.Revoke)
	device := r.Group("/edge/device", body, h.DeviceAuth)
	device.POST("/heartbeat", timeout, h.Heartbeat)
	// Poll's 20-second contract must not inherit the normal 15-second guard.
	device.GET("/poll", middleware.Timeout(25*time.Second), h.Poll)
	device.POST("/controls/:control_id/ack", timeout, h.AckControl)
	tasks := device.Group("/tasks", timeout, h.TaskAuthorization)
	tasks.POST("/:id/ack", agent.TaskAck)
	tasks.POST("/:id/stream", agent.TaskStream)
	tasks.POST("/:id/done", agent.TaskDone)
	tasks.POST("/:id/fail", agent.TaskFail)
}

func SetupRoutes(r *gin.Engine, cfg *config.Config, authMW *middleware.AuthMiddleware, jwtSecret string, cacheClient *cache.Client, authHandler *handler.AuthHandler, wsHandler *handler.WebSocketHandler, deviceHandler *handler.DeviceHandler, contactHandler *handler.ContactHandler, sessionHandler *handler.SessionHandler, messageHandler *handler.MessageHandler, agentHandler *handler.AgentHandler, customAgentHandler *handler.CustomAgentHandler, attachmentHandler *handler.AttachmentHandler, notificationHandler *handler.NotificationHandler, healthHandler *handler.HealthHandler, publicHandler *handler.PublicHandler, oidcHandler *handler.OIDCHandler, agentProfileHandler *handler.AgentProfileHandler, skillHandler *handler.SkillHandler, mcpHandler *handler.MCPServerHandler, marketHandler *handler.MarketHandler, pbHandler *handler.ProviderBindingHandler, targetHandler *handler.ExecutionTargetHandler, auditHandler *handler.AuditHandler, relayHandler *handler.RelayHandler, agentTeamHandler *handler.AgentTeamHandler, documentHandler *handler.DocumentHandler, settingsHandler *handler.UserSettingsHandler, workspaceHandlers ...*handler.WorkspaceHandler) error {
	var workspaceHandler *handler.WorkspaceHandler
	if len(workspaceHandlers) > 0 {
		workspaceHandler = workspaceHandlers[0]
	}
	corsMiddleware, err := middleware.CORS(cfg.Server.Env)
	if err != nil {
		return fmt.Errorf("CORS middleware init failed: %w", err)
	}
	r.Use(corsMiddleware)
	r.Use(middleware.APIVersion())
	// BodyLimit and Timeout are mounted per top-level group below instead of
	// engine-wide: /client/attachments needs its own upload-sized body limit
	// plus a longer/streaming timeout, and engine-level middleware would be
	// inherited by every route with no way to exempt a single group.
	r.Use(middleware.GlobalRateLimit(cacheClient))
	r.Use(middleware.RequestID())
	r.Use(reqlog.AccessLogGin())
	r.Use(middleware.PrometheusMiddleware())
	// A method mismatch must answer 405 (with an Allow header), not 404.
	// Without this flag gin ignores the NoMethod handler registered below and
	// routes every wrong-method request to NoRoute, which both hides the fact
	// that the path exists under another method and diverges from edge-server,
	// which already answers 405 for the same class of request (#2154).
	// CORS preflight is unaffected: OPTIONS is aborted by the CORS middleware,
	// which gin also chains in front of the 405 handler.
	r.HandleMethodNotAllowed = true
	r.NoRoute(func(c *gin.Context) {
		handler.Fail(c, sharederr.ErrNotFound)
	})
	r.NoMethod(func(c *gin.Context) {
		handler.Fail(c, sharederr.ErrMethodNotAllowed)
	})

	// Default request guards for every top-level group; /client/attachments
	// is registered separately below with upload-specific limits.
	guardBody := middleware.BodyLimit(config.DefaultRequestBodyLimit)
	guardTimeout := middleware.Timeout(config.DefaultRequestTimeout)
	setupPairedEdgeRoutes(r, authMW, cacheClient, pairedHandler(deviceHandler), agentHandler)

	if healthHandler != nil {
		r.GET("/health", guardBody, guardTimeout, healthHandler.Check)
		r.GET("/health/live", guardBody, guardTimeout, healthHandler.Live)
		r.GET("/health/ready", guardBody, guardTimeout, healthHandler.Ready)
	} else {
		// Probes must not claim more than this process verified. With no
		// HealthHandler wired there is no dependency probe behind /health or
		// /health/ready at all, so answering 200/ready:true would let
		// orchestrators, compose healthchecks and CI gates send traffic to a
		// process whose DB/Redis/migration state nobody checked. Both answer
		// 503/unavailable, mirroring the envelope the wired HealthHandler.Ready
		// uses for its own degraded answer.
		//
		// This fallback is unreachable in a real deployment: App.Run wires
		// HealthHandler unconditionally before the listener starts
		// (internal/app/wiring.go), so live probes always reach the wired
		// handler, which keeps answering 200 on /health even when degraded.
		healthUnavailable := func(c *gin.Context) {
			c.JSON(http.StatusServiceUnavailable, handler.Response{
				Code: errcode.OK.Code,
				Data: gin.H{"status": "unavailable", "ready": false, "live": true},
			})
		}
		r.GET("/health", guardBody, guardTimeout, healthUnavailable)
		// /health/live stays 200/live:true: the process answering the probe is
		// itself the liveness proof, and a 503 here would get orchestrators to
		// restart a process that is merely missing its health wiring.
		r.GET("/health/live", guardBody, guardTimeout, func(c *gin.Context) {
			handler.OK(c, gin.H{"status": "ok", "live": true})
		})
		r.GET("/health/ready", guardBody, guardTimeout, healthUnavailable)
	}

	// Dev-only debug endpoint — returns an intentional 500 to verify error handling.
	// Enabled only when log_level is "debug".
	if cfg.Server.LogLevel == "debug" {
		r.GET("/debug/panic", guardBody, guardTimeout, func(c *gin.Context) {
			handler.Fail(c, sharederr.ErrInternal.WithMessage("deliberate test error from /debug/panic"))
		})
	}

	// Public API — no auth required (official website hub.example.invalid)
	if publicHandler != nil {
		public := r.Group("/api/public")
		public.Use(guardBody, guardTimeout)
		{
			public.GET("/stats", publicHandler.Stats)
		}
	}

	client := r.Group("/client")
	client.Use(guardBody, guardTimeout)
	{
		// WS upgrade: IP rate limit + JWT parse + shared hub-session purpose/device gate
		// (AuthMiddleware.WSHandler() embeds the RequireHubSession policy; chain is belt-and-suspenders).
		client.GET("/ws", middleware.WSIPRateLimit(), authMW.WSHandler(), authMW.RequireHubSession(), wsHandler.ServeWS)

		auth := client.Group("/auth")
		{
			auth.POST("/refresh", middleware.RateLimit(cacheClient, config.AuthLoginRateLimit, config.AuthRateLimitWindow, middleware.IPKey), authHandler.Refresh)

			// Account OIDC (the only external auth entry point)
			registerAccountAuthRoutes(auth, authMW, cacheClient, oidcHandler)
		}

		authProtected := client.Group("/auth")
		authProtected.Use(authMW.Handler())
		authProtected.Use(authMW.RequireHubSession())
		{
			authProtected.GET("/me", authHandler.Me)
			authProtected.POST("/logout", authHandler.Logout)
			authProtected.PUT("/profile", authHandler.UpdateProfile)
		}

		contacts := client.Group("/contacts")
		contacts.Use(authMW.Handler())
		contacts.Use(authMW.RequireHubSession())
		{
			contacts.GET("/search", contactHandler.SearchUser)
			contacts.GET("/friend-requests", contactHandler.ListFriendRequests)
			contacts.POST("/friend-requests", contactHandler.SendFriendRequest)
			contacts.POST("/friend-requests/:id/accept", contactHandler.AcceptFriendRequest)
			contacts.POST("/friend-requests/:id/reject", contactHandler.RejectFriendRequest)
			contacts.GET("", contactHandler.ListContacts)
			contacts.DELETE("/:user_id", contactHandler.RemoveContact)
			contacts.POST("/:user_id/block", contactHandler.BlockContact)
			contacts.POST("/:user_id/unblock", contactHandler.UnblockContact)
			contacts.PUT("/:user_id/remark", contactHandler.UpdateRemark)
		}

		sessions := client.Group("/sessions")
		sessions.Use(authMW.Handler())
		sessions.Use(authMW.RequireHubSession())
		{
			sessions.GET("", sessionHandler.List)
			sessions.POST("", sessionHandler.Create)
			sessions.POST("/private", sessionHandler.CreatePrivate)
			sessions.POST("/group", sessionHandler.CreateGroup)
			sessions.POST("/:id/members", sessionHandler.AddMembers)
			sessions.DELETE("/:id/members/:target_user_id", sessionHandler.RemoveMember)
			sessions.POST("/:id/leave", sessionHandler.Leave)
			sessions.POST("/:id/transfer-owner", sessionHandler.TransferOwner)
			sessions.POST("/:id/dissolve", sessionHandler.Dissolve)
			sessions.PUT("/:id/info", sessionHandler.UpdateGroupInfo)
			sessions.PUT("/:id/settings", sessionHandler.UpdateMemberSettings)
			sessions.DELETE("/:id", sessionHandler.DeleteForMe)

			sessions.POST("/:id/messages", messageHandler.SendMessage)
			sessions.GET("/:id/messages", messageHandler.GetMessages)
			sessions.GET("/:id/messages/sync", messageHandler.GetIncrementalMessages)

			sessions.GET("/:id/pins", messageHandler.ListPins)
			sessions.POST("/:id/read", messageHandler.MarkRead)

			sessions.POST("/:id/agents", agentHandler.AddAgentToSession)

			sessions.GET("/:id/messages/search", messageHandler.SearchSessionMessages)
			sessions.GET("/search", sessionHandler.SearchSessions)
		}

		messages := client.Group("/messages")
		messages.Use(authMW.Handler())
		messages.Use(authMW.RequireHubSession())
		{
			messages.POST("/:id/recall", messageHandler.RecallMessage)
			messages.PUT("/:id", messageHandler.EditMessage)
			messages.POST("/:id/pin", messageHandler.PinMessage)
			messages.DELETE("/:id/pin", messageHandler.UnpinMessage)
			messages.GET("/:id/reactions", messageHandler.ListMessageReactions)
			messages.POST("/:id/reactions", messageHandler.AddMessageReaction)
			messages.DELETE("/:id/reactions", messageHandler.RemoveMessageReaction)
			messages.POST("/:id/forward", messageHandler.ForwardMessage)
			messages.GET("/search", messageHandler.SearchMessages)
		}

		notifications := client.Group("/notifications")
		notifications.Use(authMW.Handler())
		notifications.Use(authMW.RequireHubSession())
		{
			notifications.GET("", notificationHandler.ListNotifications)
			notifications.POST("/:id/read", notificationHandler.MarkRead)
			notifications.POST("/read-all", notificationHandler.ReadAll)
		}

		// Settings (user preferences — per-user key-value store)
		if settingsHandler != nil {
			settings := client.Group("/settings")
			settings.Use(authMW.Handler())
			settings.Use(authMW.RequireHubSession())
			{
				settings.GET("", settingsHandler.GetSettings)
				settings.PATCH("", settingsHandler.PatchSettings)
			}
		}
	}

	// Attachments are registered on a standalone group (not under the /client
	// group above) so they do not inherit the default guards: uploads need the
	// upload-sized body limit and the longer UploadRequestTimeout; downloads
	// use TimeoutStream so large files are streamed instead of being buffered
	// in memory by the timeout middleware. Probe is a small JSON preflight and
	// keeps the default guards.
	uploadMaxSize := cfg.Upload.MaxSize
	if uploadMaxSize <= 0 {
		uploadMaxSize = config.DefaultMaxUploadSize
	}
	attachments := r.Group("/client/attachments")
	attachments.Use(authMW.Handler())
	attachments.Use(authMW.RequireHubSession())
	{
		attachments.POST("/probe", guardBody, guardTimeout, attachmentHandler.Probe)
		attachments.POST("", middleware.BodyLimit(uploadMaxSize+uploadMultipartHeadroom), middleware.Timeout(config.UploadRequestTimeout), attachmentHandler.Upload)
		attachments.GET("/:id", middleware.TimeoutStream(config.UploadRequestTimeout), attachmentHandler.Download)
	}

	edge := r.Group("/edge")
	edge.Use(guardBody, guardTimeout)
	edge.Use(authMW.Handler())
	edge.Use(authMW.RequireHubSession())
	edge.Use(middleware.DeviceTypeCheck("desktop"))
	{
		// Desktop device registration (authenticated, desktop device type only).
		// Per-IP frequency limit: AuthRegisterRateLimit (3) requests per
		// AuthRateLimitWindow, keyed by client IP — same shape as
		// /cloud/edge/register (#2185). The route is session-authenticated, so
		// this bounds per-IP re-registration churn, not identity. Non-auth path
		// semantics apply on Redis outage (/edge/* is outside /client/auth/):
		// AGENTHUB_RATE_LIMIT_FAIL_OPEN (default fail-open). Re-registering an
		// existing device_id still counts against the frequency window.
		edge.POST("/devices/register", middleware.RateLimit(cacheClient, config.AuthRegisterRateLimit, config.AuthRateLimitWindow, middleware.IPKey), deviceHandler.Register)
		legacyCallback := legacyCallbackMiddleware(deviceHandler)
		edge.POST("/agent-tasks/:id/ack", legacyCallback, agentHandler.TaskAck)
		edge.POST("/agent-tasks/:id/stream", legacyCallback, agentHandler.TaskStream)
		edge.POST("/agent-tasks/:id/done", legacyCallback, agentHandler.TaskDone)
		edge.POST("/agent-tasks/:id/fail", legacyCallback, agentHandler.TaskFail)
	}

	// Cloud Edge registration (authenticated, no device type restriction).
	// Per-IP frequency limit: AuthRegisterRateLimit (3) requests per
	// AuthRateLimitWindow, keyed by client IP — same shape as /client/auth
	// login/register limits. Non-auth path semantics apply on Redis outage:
	// AGENTHUB_RATE_LIMIT_FAIL_OPEN (default fail-open). The per-user device
	// count cap is enforced in the device service (cloud_edge quota,
	// AGENTHUB_MAX_CLOUD_EDGE_DEVICES) and rejects new device_ids with 403
	// device_limit_exceeded once the cap is reached.
	cloud := r.Group("/cloud")
	cloud.Use(guardBody, guardTimeout)
	cloud.Use(authMW.Handler())
	cloud.Use(authMW.RequireHubSession())
	{
		cloud.POST("/edge/register", middleware.RateLimit(cacheClient, config.AuthRegisterRateLimit, config.AuthRateLimitWindow, middleware.IPKey), deviceHandler.CloudEdgeRegister)
	}

	web := r.Group("/web")
	web.Use(guardBody, guardTimeout)
	web.Use(authMW.Handler())
	web.Use(authMW.RequireHubSession())
	web.Use(middleware.DeviceTypeCheck("web", "mobile"))
	{
		web.POST("/agent-tasks", agentHandler.TriggerTask)
		web.POST("/agent-tasks/:id/cancel", agentHandler.CancelTask)
		web.POST("/agent-tasks/:id/regenerate", agentHandler.RegenerateTask)
		web.GET("/agent-tasks/:id/summary", agentHandler.TaskEventSummary)
		web.GET("/agent-tasks/:id/events/summary", agentHandler.TaskEventSummary)
		web.GET("/agent-tasks/:id/events", agentHandler.TaskEvents)
		web.GET("/agent-tasks/:id/approvals", agentHandler.TaskApprovals)
		web.POST("/agent-tasks/:id/approvals/:approval_id/decide", agentHandler.DecideTaskApproval)
		web.GET("/agent-tasks/:id/artifacts", agentHandler.TaskArtifacts)
		web.GET("/custom-agents", customAgentHandler.List)
		web.POST("/custom-agents", customAgentHandler.Create)
		web.PUT("/custom-agents/:id", customAgentHandler.Update)
		web.DELETE("/custom-agents/:id", customAgentHandler.Delete)

		// Agent Profiles
		if agentProfileHandler != nil {
			web.GET("/agent-profiles", agentProfileHandler.ListProfiles)
			web.POST("/agent-profiles", agentProfileHandler.CreateProfile)
			web.GET("/agent-profiles/:id", agentProfileHandler.GetProfile)
			web.PATCH("/agent-profiles/:id", agentProfileHandler.UpdateProfile)
			web.DELETE("/agent-profiles/:id", agentProfileHandler.DeleteProfile)
			web.POST("/agent-profiles/:id/publish", authMW.RequireAdmin(), agentProfileHandler.PublishProfile)
			web.POST("/agent-profiles/:id/install", agentProfileHandler.InstallProfile)
		}

		// Skills
		if skillHandler != nil {
			web.GET("/skills", skillHandler.ListSkills)
			web.POST("/skills", skillHandler.CreateSkill)
			web.GET("/skills/:id", skillHandler.GetSkill)
			web.PUT("/skills/:id", skillHandler.UpdateSkill)
			web.DELETE("/skills/:id", skillHandler.DeleteSkill)
			web.POST("/skills/:id/publish", authMW.RequireAdmin(), skillHandler.PublishSkill)
			web.POST("/skills/:id/unpublish", authMW.RequireAdmin(), skillHandler.UnpublishSkill)
		}

		// MCP Servers
		if mcpHandler != nil {
			web.GET("/mcp-servers", mcpHandler.ListMCPServers)
			web.POST("/mcp-servers", mcpHandler.CreateMCPServer)
			web.GET("/mcp-servers/:id", mcpHandler.GetMCPServer)
			web.PUT("/mcp-servers/:id", mcpHandler.UpdateMCPServer)
			web.DELETE("/mcp-servers/:id", mcpHandler.DeleteMCPServer)
			web.POST("/mcp-servers/:id/publish", authMW.RequireAdmin(), mcpHandler.PublishMCPServer)
			web.POST("/mcp-servers/:id/unpublish", authMW.RequireAdmin(), mcpHandler.UnpublishMCPServer)
		}

		// Market
		if marketHandler != nil {
			web.GET("/market/profiles", marketHandler.SearchMarketProfiles)
			web.GET("/market/profiles/:id", marketHandler.GetMarketProfile)
			web.POST("/market/profiles/:id/install", marketHandler.InstallMarketProfile)
			web.POST("/market/profiles/:id/rate", marketHandler.RateMarketProfile)
		}

		// Provider Bindings
		if pbHandler != nil {
			web.GET("/provider-bindings", pbHandler.List)
			web.POST("/provider-bindings", pbHandler.Create)
			web.PUT("/provider-bindings/:id", pbHandler.Update)
			web.DELETE("/provider-bindings/:id", pbHandler.Delete)
		}

		// Execution Targets
		if targetHandler != nil {
			web.GET("/execution-targets", targetHandler.ListTargets)
			web.POST("/execution-targets", targetHandler.CreateTarget)
			web.GET("/execution-targets/:id", targetHandler.GetTarget)
			web.PATCH("/execution-targets/:id", targetHandler.UpdateTarget)
			web.DELETE("/execution-targets/:id", targetHandler.DeleteTarget)
			web.POST("/execution-targets/:id/ping", targetHandler.PingTarget)
		}

		// Documents (Docs Hub)
		if documentHandler != nil {
			web.GET("/documents", documentHandler.ListDocuments)
			web.POST("/documents", documentHandler.CreateDocument)
			web.GET("/documents/:id", documentHandler.GetDocument)
			web.PATCH("/documents/:id", documentHandler.UpdateDocument)
			web.DELETE("/documents/:id", documentHandler.DeleteDocument)
		}

		// Projects backed by Hub workspaces
		if workspaceHandler != nil {
			web.GET("/projects", workspaceHandler.ListWorkspaces)
			web.POST("/projects", workspaceHandler.CreateWorkspace)
			web.GET("/projects/:id", workspaceHandler.GetWorkspace)
			web.PATCH("/projects/:id", workspaceHandler.UpdateWorkspace)
			web.GET("/projects/:id/threads", workspaceHandler.ListProjectThreads)
			web.POST("/projects/:id/threads", workspaceHandler.CreateProjectThread)
			web.GET("/projects/:id/threads/:threadId/messages", workspaceHandler.ListProjectThreadMessages)
			web.POST("/projects/:id/threads/:threadId/messages", workspaceHandler.CreateProjectThreadMessage)
		}

		// Audit Events
		if auditHandler != nil {
			web.GET("/audit-events", authMW.RequireAdmin(), auditHandler.ListAuditEvents)
		}

		// Relay Commands
		if relayHandler != nil {
			web.POST("/relay/commands", authMW.RequireAdmin(), relayHandler.CreateCommand)
			web.GET("/relay/commands/:id", authMW.RequireAdmin(), relayHandler.GetCommand)
			web.POST("/relay/commands/:id/ack", authMW.RequireAdmin(), relayHandler.AckCommand)
			web.POST("/relay/commands/:id/device-ack", relayHandler.DeviceAckCommand)
		}

		// Devices
		web.GET("/devices", deviceHandler.ListDevices)

		// Agent Teams
		if agentTeamHandler != nil {
			web.POST("/agent-teams", agentTeamHandler.CreateTeam)
			web.GET("/agent-teams", agentTeamHandler.ListTeams)
			web.GET("/agent-teams/:id", agentTeamHandler.GetTeam)
			web.PUT("/agent-teams/:id", agentTeamHandler.UpdateTeam)
			web.DELETE("/agent-teams/:id", agentTeamHandler.DeleteTeam)
			web.POST("/agent-teams/:id/members", agentTeamHandler.AddMember)
			web.DELETE("/agent-teams/:id/members/:member_id", agentTeamHandler.RemoveMember)
			web.POST("/agent-teams/:id/runs", agentTeamHandler.StartRun)
			web.GET("/agent-teams/:id/runs", agentTeamHandler.ListRuns)
			web.GET("/agent-teams/:id/runs/:run_id", agentTeamHandler.GetRun)
			web.GET("/agent-teams/:id/runs/:run_id/state", agentTeamHandler.GetRunState)
			web.GET("/agent-teams/:id/runs/:run_id/tasks", agentTeamHandler.ListTeamTasks)
			web.GET("/agent-teams/:id/runs/:run_id/events", agentTeamHandler.ListTeamEvents)
			web.POST("/agent-teams/:id/runs/:run_id/route-decisions", agentTeamHandler.HandleRouteDecision)
			web.POST("/agent-teams/:id/runs/:run_id/approvals/:approval_id/decide", agentTeamHandler.DecideApproval)
			web.POST("/agent-teams/:id/runs/:run_id/conflicts/:conflict_id/resolve", agentTeamHandler.ResolveConflict)
			web.POST("/agent-teams/:id/runs/:run_id/assignments", agentTeamHandler.CreateAssignment)
			web.POST("/agent-teams/:id/runs/:run_id/assignments/:assignment_id/dispatch", agentTeamHandler.DispatchAssignment)
			web.POST("/agent-teams/:id/runs/:run_id/assignments/:assignment_id/complete", agentTeamHandler.CompleteAssignment)
			web.POST("/agent-teams/:id/runs/:run_id/assignments/:assignment_id/fail", agentTeamHandler.FailAssignment)
			web.GET("/agent-teams/:id/runs/:run_id/assignments", agentTeamHandler.ListAssignments)
			// Compete summary (authenticated web endpoint).
			web.GET("/team-runs/:id/compete-summary", agentTeamHandler.CompeteSummary)
			// Human review gate (authenticated web endpoint).
			web.POST("/team-runs/:id/review-decision", agentTeamHandler.ReviewDecision)
		}
	}
	return nil
}

// registerAccountAuthRoutes keeps OIDC and its optional browser surface under
// the existing /client/auth group, with the same middleware and enablement.
func registerAccountAuthRoutes(auth *gin.RouterGroup, authMW *middleware.AuthMiddleware, cacheClient *cache.Client, oidcHandler *handler.OIDCHandler) {
	if oidcHandler == nil {
		return
	}
	auth.POST("/oidc/authorize", middleware.RateLimit(cacheClient, config.AuthLoginRateLimit, config.AuthRateLimitWindow, middleware.IPKey), oidcHandler.PostOIDCAuthorize)
	auth.POST("/oidc/callback", middleware.RateLimit(cacheClient, config.AuthLoginRateLimit, config.AuthRateLimitWindow, middleware.IPKey), oidcHandler.PostOIDCCallback)
	browser := oidcHandler.Browser
	if browser == nil {
		return
	}
	auth.POST("/oidc/backchannel-logout", browser.BackchannelLogout)
	if !browser.Enabled() {
		return
	}
	auth.POST("/browser/authorize", middleware.RateLimit(cacheClient, config.AuthLoginRateLimit, config.AuthRateLimitWindow, middleware.IPKey), browser.Authorize)
	auth.POST("/browser/callback", middleware.RateLimit(cacheClient, config.AuthLoginRateLimit, config.AuthRateLimitWindow, middleware.IPKey), browser.Callback)
	auth.GET("/browser/logout/account/callback", browser.AccountLogoutCallback)
	protected := auth.Group("/browser", authMW.Handler(), authMW.RequireHubSession())
	protected.GET("/session", browser.Session)
	protected.POST("/logout", browser.Logout)
	protected.POST("/logout/account", browser.AccountLogout)
}
