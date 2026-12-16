package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"qr-task2/internal/model"
	"qr-task2/internal/service"
	"qr-task2/internal/store"
	"qr-task2/internal/ws"
)

type DeviceHandler struct {
	Store   *store.Store
	Auth    *service.AuthService
	Hub     *ws.Hub
	TaskSvc *service.TaskService
	Cfg     *service.AppConfig
}

var deviceKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)

// maxWaitingEnrollments caps how many phones can wait at once, so an open
// endpoint cannot flood the admin's list.
const maxWaitingEnrollments = 100

// Enroll is polled by a phone that has no token yet. The first call files a
// request and returns the pair code to show; once an admin approves it, the
// call returns the device token. Calling again after approval issues a fresh
// token, so a phone that lost its token recovers by polling again.
func (h *DeviceHandler) Enroll(c *gin.Context) {
	var req struct {
		DeviceKey  string `json:"device_key"`
		Model      string `json:"model"`
		AppVersion string `json:"app_version"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || !deviceKeyPattern.MatchString(req.DeviceKey) {
		c.JSON(http.StatusBadRequest, Err("device_key 需为 16 到 64 位字母、数字、- 或 _"))
		return
	}
	phoneModel, appVersion, ip := clip(req.Model, 64), clip(req.AppVersion, 32), c.ClientIP()

	e, err := h.Store.GetEnrollmentByKey(c, req.DeviceKey)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if h.Store.CountWaitingEnrollments(c) >= maxWaitingEnrollments {
			c.JSON(http.StatusOK, R(429, "等待接入的手机太多，请稍后再试", nil))
			return
		}
		e = &model.Enrollment{DeviceKey: req.DeviceKey, Model: phoneModel, AppVersion: appVersion, IP: ip}
		for range 20 {
			if e.PairCode = service.GeneratePairCode(); !h.Store.PairCodeInUse(c, e.PairCode) {
				break
			}
		}
		if err := h.Store.CreateEnrollment(c, e); err != nil {
			c.JSON(http.StatusInternalServerError, Err("申请失败"))
			return
		}
		c.JSON(http.StatusOK, OK(gin.H{"status": "pending", "pair_code": e.PairCode}))
		return
	case err != nil:
		c.JSON(http.StatusInternalServerError, Err("申请失败"))
		return
	}

	_ = h.Store.TouchEnrollment(c, e.ID, phoneModel, appVersion, ip)
	switch e.Status {
	case "pending":
		c.JSON(http.StatusOK, OK(gin.H{"status": "pending", "pair_code": e.PairCode}))
	case "rejected":
		c.JSON(http.StatusOK, OK(gin.H{"status": "rejected"}))
	default:
		dev, err := h.Store.GetDeviceByID(c, *e.DeviceID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, Err("查询设备失败"))
			return
		}
		token, err := h.Auth.GenerateDeviceToken(strconv.FormatInt(dev.ID, 10))
		if err != nil {
			c.JSON(http.StatusInternalServerError, Err("生成令牌失败"))
			return
		}
		if err := h.Store.SetDeviceToken(c, dev.ID, service.TokenHash(token)); err != nil {
			c.JSON(http.StatusInternalServerError, Err("生成令牌失败"))
			return
		}
		c.JSON(http.StatusOK, OK(gin.H{"status": "approved", "token": token, "device_id": dev.ID, "name": dev.Name}))
	}
}

// clip trims s and cuts it to at most n characters.
func clip(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

func (h *DeviceHandler) WebSocket(c *gin.Context) {
	deviceID := getDeviceID(c)
	if err := h.Hub.Upgrade(c.Writer, c.Request, deviceID); err != nil {
		slog.Error("ws upgrade", "err", err)
		return
	}
}

// SetupHubCallbacks wires the WS hub events to business logic.
func (h *DeviceHandler) SetupHubCallbacks() {
	h.Hub.OnConnect = func(deviceID int64, ip string) {
		ctx := context.Background()
		if err := h.Store.UpdateHeartbeat(ctx, deviceID, ip); err != nil {
			slog.Error("mark online", "err", err)
		}
		_ = h.Store.InsertDeviceEvent(ctx, deviceID, nil, "online", map[string]any{"ip": ip})
	}

	h.Hub.OnHeartbeat = func(deviceID int64, ip string, data json.RawMessage) {
		ctx := context.Background()
		if err := h.Store.UpdateHeartbeat(ctx, deviceID, ip); err != nil {
			slog.Error("heartbeat update", "err", err)
		}
		if len(data) == 0 {
			return
		}
		var hb struct {
			AppVersion string          `json:"app_version"`
			Battery    *int            `json:"battery"`
			Signal     *int            `json:"signal"`
			Sims       []simReport     `json:"sims"`
			Extra      json.RawMessage `json:"extra"`
		}
		if err := json.Unmarshal(data, &hb); err != nil {
			slog.Warn("heartbeat: bad data", "device", deviceID, "err", err)
			return
		}
		meta := map[string]any{}
		if hb.Battery != nil {
			meta["battery"] = *hb.Battery
		}
		if hb.Signal != nil {
			meta["signal"] = *hb.Signal
		}
		_ = h.Store.UpdateDeviceInfo(ctx, deviceID, hb.AppVersion, meta)
		if len(hb.Sims) > 0 {
			h.syncSims(deviceID, hb.Sims)
		}
	}

	h.Hub.OnAck = func(deviceID int64, taskID int64) bool {
		ok, err := h.TaskSvc.HandleAck(context.Background(), deviceID, taskID)
		if err != nil {
			slog.Error("ack task", "err", err, "task", taskID, "device", deviceID)
		}
		return ok
	}

	h.Hub.OnResult = func(deviceID int64, taskID int64, success bool, errMsg string) {
		if err := h.TaskSvc.HandleResult(context.Background(), deviceID, taskID, success, errMsg); err != nil {
			slog.Error("handle result", "err", err, "task", taskID, "device", deviceID)
		}
	}

	h.Hub.OnSims = func(deviceID int64, raw json.RawMessage) {
		var sims []simReport
		if err := json.Unmarshal(raw, &sims); err != nil {
			slog.Warn("sims: bad data", "device", deviceID, "err", err)
			return
		}
		h.syncSims(deviceID, sims)
	}

	h.Hub.OnDisconnect = func(deviceID int64) {
		ctx := context.Background()
		_ = h.Store.SetDeviceOffline(ctx, deviceID)
		_ = h.Store.InsertDeviceEvent(ctx, deviceID, nil, "offline", nil)
		if n, _ := h.Store.ReturnDeviceTasks(ctx, deviceID); n > 0 {
			slog.Warn("device disconnected, returned tasks", "device", deviceID, "count", n)
		}
	}
}

type simReport struct {
	Slot    int    `json:"slot"`
	Phone   string `json:"phone"`
	ICCID   string `json:"iccid"`
	Carrier string `json:"carrier"`
	// InService false: not registered on any network. Older apps leave it out, which counts as in service.
	InService *bool `json:"in_service"`
}

func (h *DeviceHandler) syncSims(deviceID int64, sims []simReport) {
	ctx := context.Background()
	for _, sr := range sims {
		// The number is optional: many SIMs do not expose it.
		// Such a card is still usable; an admin can fill in the number in 设备.
		sr.Phone = strings.TrimSpace(sr.Phone)
		sr.ICCID = strings.TrimSpace(sr.ICCID)
		if sr.Slot < 0 || sr.Slot > 7 {
			slog.Warn("sims: bad slot", "device", deviceID, "slot", sr.Slot)
			continue
		}
		sim := &model.Sim{
			DeviceID:    deviceID,
			Slot:        sr.Slot,
			PhoneNumber: sr.Phone,
			ICCID:       sr.ICCID,
			Carrier:     sr.Carrier,
			NoService:   sr.InService != nil && !*sr.InService,
		}
		swapped, err := h.Store.UpsertSim(ctx, sim)
		if err != nil {
			slog.Error("upsert sim", "err", err, "phone", sr.Phone)
			continue
		}
		if swapped {
			_ = h.Store.InsertDeviceEvent(ctx, deviceID, nil, "sim_changed",
				map[string]any{"slot": sr.Slot, "phone": sr.Phone})
		}
	}
}
