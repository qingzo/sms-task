package api

import (
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"qr-task2/internal/service"
	"qr-task2/internal/store"
)

func RequestLogger() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		slog.Info("request",
			"method", c.Request.Method,
			"path", c.Request.URL.Path,
			"status", c.Writer.Status(),
			"ms", time.Since(start).Milliseconds(),
			"ip", c.ClientIP(),
		)
	}
}

func AdminAuth(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractToken(c.Request)
		if token == "" {
			c.JSON(http.StatusUnauthorized, R(401, "未登录", nil))
			c.Abort()
			return
		}
		claims, err := auth.ParseToken(token)
		if err != nil || claims.Role != "admin" {
			c.JSON(http.StatusUnauthorized, R(401, "登录已过期", nil))
			c.Abort()
			return
		}
		id, _ := strconv.ParseInt(claims.Subject, 10, 64)
		c.Set("admin_id", id)
		c.Next()
	}
}

func ClientAuth(auth *service.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractToken(c.Request)
		if token == "" {
			c.JSON(http.StatusUnauthorized, R(401, "未登录", nil))
			c.Abort()
			return
		}
		claims, err := auth.ParseToken(token)
		if err != nil || claims.Role != "client" {
			c.JSON(http.StatusUnauthorized, R(401, "登录已过期", nil))
			c.Abort()
			return
		}
		id, _ := strconv.ParseInt(claims.Subject, 10, 64)
		c.Set("card_id", id)
		c.Next()
	}
}

// DeviceAuth accepts a device token from the Authorization header or ?token=.
// Besides the signature it checks the token against the one last issued by enroll,
// so issuing a new token or removing the device revokes the old one.
func DeviceAuth(auth *service.AuthService, st *store.Store) gin.HandlerFunc {
	return func(c *gin.Context) {
		token := extractToken(c.Request)
		if token == "" {
			// Also check query param for WS
			token = c.Query("token")
		}
		if token == "" {
			c.JSON(http.StatusUnauthorized, R(401, "未授权", nil))
			c.Abort()
			return
		}
		claims, err := auth.ParseToken(token)
		if err != nil || claims.Role != "device" {
			c.JSON(http.StatusUnauthorized, R(401, "设备token无效", nil))
			c.Abort()
			return
		}
		id, _ := strconv.ParseInt(claims.Subject, 10, 64)
		dev, err := st.GetDeviceByID(c, id)
		if err != nil || dev.TokenHash != service.TokenHash(token) {
			c.JSON(http.StatusUnauthorized, R(401, "令牌已失效，请重新申请接入", nil))
			c.Abort()
			return
		}
		c.Set("device_id", id)
		c.Next()
	}
}

func extractToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(h, "Bearer ") {
		return h[7:]
	}
	return ""
}

// ── Response helpers ──

type Resp struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data any    `json:"data,omitempty"`
}

func R(code int, msg string, data any) Resp {
	return Resp{Code: code, Msg: msg, Data: data}
}

func OK(data any) Resp {
	return R(0, "ok", data)
}

func Err(msg string) Resp {
	return R(400, msg, nil)
}

func getAdminID(c *gin.Context) int64 {
	v, _ := c.Get("admin_id")
	id, _ := v.(int64)
	return id
}

func getCardID(c *gin.Context) int64 {
	v, _ := c.Get("card_id")
	id, _ := v.(int64)
	return id
}

func getDeviceID(c *gin.Context) int64 {
	v, _ := c.Get("device_id")
	id, _ := v.(int64)
	return id
}
