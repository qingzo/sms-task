package api

import (
	"github.com/gin-gonic/gin"

	"qr-task2/internal/service"
)

func SetupRouter(admin *AdminHandler, client *ClientHandler, device *DeviceHandler, auth *service.AuthService) *gin.Engine {
	gin.SetMode(gin.ReleaseMode)
	r := gin.New()
	r.Use(gin.Recovery(), RequestLogger())

	// ── Client API ──
	cg := r.Group("/api/client")
	cg.POST("/login", client.Login)
	cAuth := cg.Group("", ClientAuth(auth))
	{
		cAuth.GET("/me", client.Me)
		cAuth.POST("/tasks", client.SubmitTasks)
		cAuth.GET("/tasks", client.ListTasks)
		cAuth.GET("/tasks/:id", client.GetTask)
	}

	// ── Admin API ──
	ag := r.Group("/api/admin")
	ag.POST("/login", admin.Login)
	aAuth := ag.Group("", AdminAuth(auth))
	{
		aAuth.GET("/dashboard", admin.Dashboard)
		aAuth.POST("/password", admin.ChangePassword)

		// Cards
		aAuth.GET("/cards", admin.ListCards)
		aAuth.POST("/cards/generate", admin.GenerateCards)
		aAuth.POST("/cards/:id/recharge", admin.RechargeCard)
		aAuth.POST("/cards/:id/adjust", admin.AdjustCard)
		aAuth.POST("/cards/:id/toggle", admin.ToggleCard)
		aAuth.GET("/cards/:id/ledger", admin.CardLedger)

		// Tasks
		aAuth.GET("/tasks", admin.ListTasks)
		aAuth.GET("/tasks/:id", admin.GetTask)
		aAuth.GET("/tasks/:id/parser-logs", admin.GetTaskParserLogs)
		aAuth.POST("/tasks/:id/cancel", admin.CancelTask)
		aAuth.POST("/tasks/:id/retry", admin.RetryTask)

		// Devices
		aAuth.GET("/devices", admin.ListDevices)
		aAuth.DELETE("/devices/:id", admin.DeleteDevice)
		aAuth.GET("/devices/:id/sims", admin.DeviceSims)
		aAuth.GET("/enrollments", admin.ListEnrollments)
		aAuth.POST("/enrollments/:id/approve", admin.ApproveEnrollment)
		aAuth.POST("/enrollments/:id/reject", admin.RejectEnrollment)
		aAuth.POST("/sims/:id/toggle", admin.ToggleSim)
		aAuth.POST("/sims/:id/limit", admin.SetSimLimits)
		aAuth.POST("/sims/:id/unfuse", admin.UnfuseSim)
		aAuth.POST("/sims/:id/phone", admin.SetSimPhone)

		// Settings
		aAuth.GET("/settings", admin.GetSettings)
		aAuth.PUT("/settings", admin.PutSettings)
		aAuth.GET("/parser-proxies", admin.GetParserProxies)
		aAuth.PUT("/parser-proxies", admin.PutParserProxies)
		aAuth.POST("/parser-proxies/test", admin.TestParserProxies)

		// Logs
		aAuth.GET("/logs", admin.ListLogs)
		aAuth.GET("/device-events", admin.ListDeviceEvents)
		aAuth.GET("/parser-logs", admin.ListParserLogs)
	}

	// ── Device API ──
	dg := r.Group("/api/device")
	dg.POST("/enroll", device.Enroll)

	// WebSocket (auth via query param)
	r.GET("/ws/device", DeviceAuth(auth, device.Store), device.WebSocket)

	return r
}
