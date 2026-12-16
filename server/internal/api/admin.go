package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"qr-task2/internal/parser"
	"qr-task2/internal/service"
	"qr-task2/internal/store"
	"qr-task2/internal/ws"
)

type AdminHandler struct {
	Store   *store.Store
	Auth    *service.AuthService
	TaskSvc *service.TaskService
	Cfg     *service.AppConfig
	Hub     *ws.Hub
}

// ── Auth ──

func (h *AdminHandler) Login(c *gin.Context) {
	var req struct {
		Username string `json:"username" binding:"required"`
		Password string `json:"password" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("请输入用户名和密码"))
		return
	}
	admin, err := h.Store.GetAdminByUsername(c, req.Username)
	if err != nil || !h.Auth.CheckPassword(admin.PasswordHash, req.Password) {
		c.JSON(http.StatusOK, R(401, "用户名或密码错误", nil))
		return
	}
	if admin.Status != "active" {
		c.JSON(http.StatusOK, R(403, "账号已禁用", nil))
		return
	}
	_ = h.Store.UpdateAdminLogin(c, admin.ID)
	token, _ := h.Auth.GenerateAdminToken(strconv.FormatInt(admin.ID, 10))
	c.JSON(http.StatusOK, OK(gin.H{"token": token, "admin": admin}))
}

// ── Dashboard ──

func (h *AdminHandler) Dashboard(c *gin.Context) {
	stats, err := h.Store.GetDashboardStats(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("统计失败"))
		return
	}
	hourly, _ := h.Store.GetHourlyStats(c)
	failReasons, _ := h.Store.GetFailReasons(c)
	c.JSON(http.StatusOK, OK(gin.H{"stats": stats, "hourly": hourly, "fail_reasons": failReasons}))
}

// ── Cards ──

func (h *AdminHandler) ListCards(c *gin.Context) {
	page := parsePage(c)
	result, err := h.Store.ListCards(c, page, c.Query("status"), c.Query("search"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

func (h *AdminHandler) GenerateCards(c *gin.Context) {
	var req struct {
		Count       int    `json:"count" binding:"required,min=1,max=100"`
		Credits     int    `json:"credits" binding:"required,min=1"`
		ExpiresDays int    `json:"expires_days"`
		BatchNo     string `json:"batch_no"`
		Remark      string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("参数错误"))
		return
	}
	cards := service.BuildCards(req.Count, req.Credits, req.ExpiresDays, req.BatchNo, req.Remark)
	if err := h.Store.CreateCards(c, cards); err != nil {
		c.JSON(http.StatusInternalServerError, Err("生成失败: "+err.Error()))
		return
	}
	adminID := getAdminID(c)
	_ = h.Store.InsertAudit(c, adminID, "generate_cards", "card", nil, nil,
		gin.H{"count": req.Count, "credits": req.Credits, "batch": req.BatchNo}, c.ClientIP())

	codes := make([]string, len(cards))
	for i, card := range cards {
		codes[i] = card.Code
	}
	c.JSON(http.StatusOK, OK(gin.H{"codes": codes, "count": len(codes)}))
}

func (h *AdminHandler) RechargeCard(c *gin.Context) {
	cardID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Amount int    `json:"amount" binding:"required,min=1"`
		Remark string `json:"remark"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("请输入充值次数"))
		return
	}
	adminID := getAdminID(c)
	before, _ := h.Store.GetCardByID(c, cardID)
	if err := h.Store.Recharge(c, cardID, req.Amount, adminID, req.Remark); err != nil {
		c.JSON(http.StatusInternalServerError, Err("充值失败"))
		return
	}
	after, _ := h.Store.GetCardByID(c, cardID)
	_ = h.Store.InsertAudit(c, adminID, "recharge", "card", &cardID, before, after, c.ClientIP())
	c.JSON(http.StatusOK, OK(gin.H{"card": after, "remaining": after.Available()}))
}

func (h *AdminHandler) AdjustCard(c *gin.Context) {
	cardID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Delta  int    `json:"delta" binding:"required"`
		Remark string `json:"remark" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("参数错误"))
		return
	}
	adminID := getAdminID(c)
	before, _ := h.Store.GetCardByID(c, cardID)
	if err := h.Store.AdjustCard(c, cardID, req.Delta, adminID, req.Remark); err != nil {
		if errors.Is(err, store.ErrNoBalance) {
			c.JSON(http.StatusOK, R(400, "扣减后剩余次数不能小于 0", nil))
			return
		}
		c.JSON(http.StatusInternalServerError, Err("调整失败"))
		return
	}
	card, _ := h.Store.GetCardByID(c, cardID)
	_ = h.Store.InsertAudit(c, adminID, "adjust_card", "card", &cardID, before,
		gin.H{"delta": req.Delta, "remark": req.Remark, "total": card.Total}, c.ClientIP())
	c.JSON(http.StatusOK, OK(gin.H{"card": card}))
}

func (h *AdminHandler) ToggleCard(c *gin.Context) {
	cardID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	adminID := getAdminID(c)
	before, _ := h.Store.GetCardByID(c, cardID)
	newStatus, err := h.Store.ToggleCard(c, cardID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("操作失败"))
		return
	}
	_ = h.Store.InsertAudit(c, adminID, "toggle_card", "card", &cardID,
		gin.H{"status": before.Status}, gin.H{"status": newStatus}, c.ClientIP())
	c.JSON(http.StatusOK, OK(gin.H{"status": newStatus}))
}

func (h *AdminHandler) CardLedger(c *gin.Context) {
	cardID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	page := parsePage(c)
	result, err := h.Store.ListCardLedger(c, cardID, page)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

// ── Tasks ──

func (h *AdminHandler) ListTasks(c *gin.Context) {
	page := parsePage(c)
	cardID, _ := strconv.ParseInt(c.Query("card_id"), 10, 64)
	result, err := h.Store.ListTasks(c, page, c.Query("status"), c.Query("search"), cardID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

func (h *AdminHandler) GetTask(c *gin.Context) {
	taskID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	task, err := h.Store.GetTaskByID(c, taskID)
	if err != nil {
		c.JSON(http.StatusOK, R(404, "任务不存在", nil))
		return
	}
	events, _ := h.Store.GetTaskEvents(c, taskID)
	c.JSON(http.StatusOK, OK(gin.H{"task": task, "events": events}))
}

func (h *AdminHandler) CancelTask(c *gin.Context) {
	taskID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	adminID := getAdminID(c)
	if err := h.TaskSvc.CancelTask(c, taskID, adminID); err != nil {
		c.JSON(http.StatusOK, R(400, err.Error(), nil))
		return
	}
	_ = h.Store.InsertAudit(c, adminID, "cancel_task", "task", &taskID, nil, nil, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

func (h *AdminHandler) RetryTask(c *gin.Context) {
	taskID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	adminID := getAdminID(c)
	if err := h.TaskSvc.RetryTask(c, taskID, adminID); err != nil {
		c.JSON(http.StatusOK, R(400, err.Error(), nil))
		return
	}
	_ = h.Store.InsertAudit(c, adminID, "retry_task", "task", &taskID, nil, nil, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

// ── Devices ──

func (h *AdminHandler) ListDevices(c *gin.Context) {
	devices, err := h.Store.ListDevices(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	result := make([]gin.H, 0, len(devices))
	for _, d := range devices {
		sims, err := h.Store.ListSimsByDevice(c, d.ID)
		if err != nil {
			c.JSON(http.StatusInternalServerError, Err("查询失败"))
			return
		}
		result = append(result, gin.H{
			"id": d.ID, "name": d.Name, "status": d.Status, "last_heartbeat_at": d.LastHeartbeatAt,
			"app_version": d.AppVersion, "ip": d.IP, "meta": d.Meta, "created_at": d.CreatedAt, "sims": sims,
		})
	}
	c.JSON(http.StatusOK, OK(result))
}

// ListEnrollments returns phones currently waiting for approval.
func (h *AdminHandler) ListEnrollments(c *gin.Context) {
	list, err := h.Store.ListWaitingEnrollments(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(list))
}

func (h *AdminHandler) ApproveEnrollment(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Name string `json:"name"`
	}
	_ = c.ShouldBindJSON(&req)
	name := strings.TrimSpace(req.Name)
	if len([]rune(name)) > 32 {
		c.JSON(http.StatusOK, R(400, "设备名称不能超过 32 个字", nil))
		return
	}
	if name == "" {
		name = "设备-" + service.GeneratePairCode()
	}
	e, deviceID, err := h.Store.ApproveEnrollment(c, id, name)
	if errors.Is(err, store.ErrEnrollmentGone) {
		c.JSON(http.StatusOK, R(400, "这个申请已经处理过了", nil))
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("接入失败"))
		return
	}
	_ = h.Store.InsertAudit(c, getAdminID(c), "approve_device", "device", &deviceID, nil,
		gin.H{"name": name, "model": e.Model, "pair_code": e.PairCode, "ip": e.IP}, c.ClientIP())
	c.JSON(http.StatusOK, OK(gin.H{"device_id": deviceID, "name": name}))
}

func (h *AdminHandler) RejectEnrollment(c *gin.Context) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	e, err := h.Store.RejectEnrollment(c, id)
	if errors.Is(err, store.ErrEnrollmentGone) {
		c.JSON(http.StatusOK, R(400, "这个申请已经处理过了", nil))
		return
	}
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("操作失败"))
		return
	}
	_ = h.Store.InsertAudit(c, getAdminID(c), "reject_device", "enrollment", &id, nil,
		gin.H{"model": e.Model, "pair_code": e.PairCode, "ip": e.IP}, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

func (h *AdminHandler) DeviceSims(c *gin.Context) {
	deviceID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	sims, err := h.Store.ListSimsByDevice(c, deviceID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(sims))
}

func (h *AdminHandler) ToggleSim(c *gin.Context) {
	simID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	newStatus, err := h.Store.ToggleSim(c, simID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("操作失败"))
		return
	}
	_ = h.Store.InsertAudit(c, getAdminID(c), "toggle_sim", "sim", &simID, nil,
		gin.H{"status": newStatus, "phone": h.Store.SimPhone(c, simID)}, c.ClientIP())
	c.JSON(http.StatusOK, OK(gin.H{"status": newStatus}))
}

func (h *AdminHandler) SetSimLimits(c *gin.Context) {
	simID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	// null = follow the default in settings
	var req struct {
		DailyLimit *int `json:"daily_limit"`
		TotalLimit *int `json:"total_limit"`
	}
	if err := c.ShouldBindJSON(&req); err != nil ||
		(req.DailyLimit != nil && *req.DailyLimit < 1) || (req.TotalLimit != nil && *req.TotalLimit < 0) {
		c.JSON(http.StatusOK, R(400, "每日上限至少为 1，总上限不能为负数（0 表示不限）", nil))
		return
	}
	if err := h.Store.SetSimLimits(c, simID, req.DailyLimit, req.TotalLimit); err != nil {
		c.JSON(http.StatusInternalServerError, Err("设置失败"))
		return
	}
	_ = h.Store.InsertAudit(c, getAdminID(c), "set_sim_limit", "sim", &simID, nil,
		gin.H{"daily_limit": req.DailyLimit, "total_limit": req.TotalLimit, "phone": h.Store.SimPhone(c, simID)}, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

func (h *AdminHandler) UnfuseSim(c *gin.Context) {
	simID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if err := h.Store.UnfuseSim(c, simID); err != nil {
		c.JSON(http.StatusInternalServerError, Err("操作失败"))
		return
	}
	_ = h.Store.InsertAudit(c, getAdminID(c), "unfuse_sim", "sim", &simID, nil,
		gin.H{"phone": h.Store.SimPhone(c, simID)}, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

// DeleteDevice takes a phone out of service; its history stays.
func (h *AdminHandler) DeleteDevice(c *gin.Context) {
	deviceID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	name, err := h.Store.DeleteDevice(c, deviceID)
	switch {
	case errors.Is(err, store.ErrDeviceBusy):
		c.JSON(http.StatusOK, R(400, "这台手机还有正在发送的短信，等结果回来后再删除", nil))
		return
	case errors.Is(err, store.ErrDeviceGone):
		c.JSON(http.StatusOK, R(404, "设备不存在或已删除", nil))
		return
	case err != nil:
		c.JSON(http.StatusInternalServerError, Err("删除失败"))
		return
	}
	// Disconnecting puts its unconfirmed tasks back in the queue; an offline
	// phone has none left, but return them anyway in case it just dropped.
	h.Hub.Kick(deviceID)
	_, _ = h.Store.ReturnDeviceTasks(c, deviceID)
	_ = h.Store.InsertAudit(c, getAdminID(c), "delete_device", "device", &deviceID, nil, gin.H{"name": name}, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

// ── Settings ──

func (h *AdminHandler) GetSettings(c *gin.Context) {
	c.JSON(http.StatusOK, OK(settingsMap(h.Cfg.Get())))
}

// settingRanges lists every editable setting with its allowed range.
var settingRanges = map[string][2]int{
	"task_expire_minutes":       {1, 1440},
	"ack_timeout_seconds":       {5, 600},
	"verify_timeout_seconds":    {30, 1800},
	"max_retry":                 {0, 10},
	"sim_daily_limit":           {1, 10000},
	"sim_total_limit":           {0, 1000000},
	"send_interval_seconds":     {0, 3600},
	"fuse_threshold":            {0, 100},
	"fuse_duration_minutes":     {1, 1440},
	"heartbeat_timeout_seconds": {30, 3600},
}

func settingsMap(v service.Values) map[string]int {
	return map[string]int{
		"task_expire_minutes": v.TaskExpireMinutes, "ack_timeout_seconds": v.AckTimeoutSeconds,
		"verify_timeout_seconds": v.VerifyTimeoutSeconds,
		"max_retry": v.MaxRetry, "sim_daily_limit": v.SimDailyLimit, "sim_total_limit": v.SimTotalLimit,
		"send_interval_seconds": v.SendIntervalSeconds, "fuse_threshold": v.FuseThreshold,
		"fuse_duration_minutes": v.FuseDurationMinutes, "heartbeat_timeout_seconds": v.HeartbeatTimeoutSeconds,
	}
}

func (h *AdminHandler) PutSettings(c *gin.Context) {
	var req map[string]int
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("参数错误"))
		return
	}
	for k, v := range req {
		r, ok := settingRanges[k]
		if !ok {
			c.JSON(http.StatusOK, R(400, "未知设置项: "+k, nil))
			return
		}
		if v < r[0] || v > r[1] {
			c.JSON(http.StatusOK, R(400, fmt.Sprintf("%s 需在 %d 到 %d 之间", k, r[0], r[1]), gin.H{"key": k}))
			return
		}
	}
	adminID := getAdminID(c)
	before := settingsMap(h.Cfg.Get())
	if err := h.Store.PutSettings(c, req, adminID); err != nil {
		c.JSON(http.StatusInternalServerError, Err("保存失败"))
		return
	}
	h.Cfg.Apply(req)
	after := settingsMap(h.Cfg.Get())
	_ = h.Store.InsertAudit(c, adminID, "update_settings", "settings", nil, before, after, c.ClientIP())
	c.JSON(http.StatusOK, OK(after))
}

func (h *AdminHandler) GetParserProxies(c *gin.Context) {
	proxies := h.Cfg.Get().ParserProxies
	if proxies == nil {
		proxies = []string{}
	}
	c.JSON(http.StatusOK, OK(gin.H{"proxies": proxies}))
}

func (h *AdminHandler) PutParserProxies(c *gin.Context) {
	var req struct {
		Proxies []string `json:"proxies"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("参数错误"))
		return
	}
	cleaned := make([]string, 0, len(req.Proxies))
	seen := make(map[string]bool, len(req.Proxies))
	for i, raw := range req.Proxies {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		norm, err := parser.ValidateProxyURL(s)
		if err != nil {
			c.JSON(http.StatusOK, R(400, fmt.Sprintf("第 %d 条代理无效：%s", i+1, err.Error()), nil))
			return
		}
		if seen[norm] {
			continue
		}
		seen[norm] = true
		cleaned = append(cleaned, norm)
	}
	if len(cleaned) > 200 {
		c.JSON(http.StatusOK, R(400, "代理池最多配置 200 条", nil))
		return
	}

	adminID := getAdminID(c)
	beforeRaw := h.Cfg.Get().ParserProxies
	if err := h.Store.PutSettingJSON(c, "parser_proxies", cleaned, adminID); err != nil {
		c.JSON(http.StatusInternalServerError, Err("保存失败"))
		return
	}
	h.Cfg.SetParserProxies(cleaned)
	_ = h.Store.InsertAudit(c, adminID, "update_parser_proxies", "settings", nil,
		gin.H{"count": len(beforeRaw), "proxies": maskProxyList(beforeRaw)},
		gin.H{"count": len(cleaned), "proxies": maskProxyList(cleaned)},
		c.ClientIP())
	c.JSON(http.StatusOK, OK(gin.H{"proxies": cleaned}))
}

func maskProxyList(list []string) []string {
	out := make([]string, len(list))
	for i, raw := range list {
		out[i] = parser.MaskProxyURL(raw)
	}
	return out
}

func (h *AdminHandler) TestParserProxies(c *gin.Context) {
	var req struct {
		Proxies []string `json:"proxies"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("参数错误"))
		return
	}

	targets := make([]string, 0, len(req.Proxies))
	seen := make(map[string]bool, len(req.Proxies))
	for _, raw := range req.Proxies {
		s := strings.TrimSpace(raw)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		targets = append(targets, s)
	}
	if len(targets) > 100 {
		c.JSON(http.StatusOK, R(400, "单次最多测试 100 条代理", nil))
		return
	}
	// Empty list tests direct connectivity from the server.
	if len(targets) == 0 {
		targets = []string{""}
	}

	results := make([]parser.ProxyTestResult, len(targets))
	sem := make(chan struct{}, 8)
	var wg sync.WaitGroup
	for i, raw := range targets {
		wg.Add(1)
		go func(idx int, proxyRaw string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			tctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
			defer cancel()
			results[idx] = parser.TestProxy(tctx, proxyRaw)
		}(i, raw)
	}
	wg.Wait()

	c.JSON(http.StatusOK, OK(gin.H{
		"target":  "https://accounts.google.com/robots.txt",
		"results": results,
	}))
}

// ── Logs ──

func (h *AdminHandler) ListLogs(c *gin.Context) {
	page := parsePage(c)
	result, err := h.Store.ListAuditLogs(c, page, c.Query("action"))
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

func (h *AdminHandler) ListDeviceEvents(c *gin.Context) {
	result, err := h.Store.ListDeviceEvents(c, parsePage(c))
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

func (h *AdminHandler) GetTaskParserLogs(c *gin.Context) {
	taskID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	logs, err := h.Store.ListTaskParserLogs(c, taskID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(logs))
}

func (h *AdminHandler) ListParserLogs(c *gin.Context) {
	onlyErr := c.Query("only_error") == "1" || c.Query("only_error") == "true"
	result, err := h.Store.ListParserLogs(c, parsePage(c), strings.TrimSpace(c.Query("step")), strings.TrimSpace(c.Query("search")), onlyErr)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

func (h *AdminHandler) ChangePassword(c *gin.Context) {
	var req struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil || len(req.New) < 8 || len(req.New) > 72 {
		c.JSON(http.StatusOK, R(400, "新密码长度需在 8 到 72 位之间", nil))
		return
	}
	adminID := getAdminID(c)
	admin, err := h.Store.GetAdminByID(c, adminID)
	if err != nil || !h.Auth.CheckPassword(admin.PasswordHash, req.Old) {
		c.JSON(http.StatusOK, R(400, "当前密码不正确", nil))
		return
	}
	hash, err := h.Auth.HashPassword(req.New)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("修改失败"))
		return
	}
	if err := h.Store.UpdateAdminPassword(c, adminID, hash); err != nil {
		c.JSON(http.StatusInternalServerError, Err("修改失败"))
		return
	}
	_ = h.Store.InsertAudit(c, adminID, "change_password", "admin", &adminID, nil, nil, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

// SetSimPhone lets an admin record a card's number when the phone cannot read it.
func (h *AdminHandler) SetSimPhone(c *gin.Context) {
	simID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var req struct {
		Phone string `json:"phone"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("参数错误"))
		return
	}
	phone := strings.ReplaceAll(strings.TrimSpace(req.Phone), " ", "")
	if phone != "" && !phonePattern.MatchString(phone) {
		c.JSON(http.StatusOK, R(400, "号码格式不正确，只能包含数字，可以以 + 开头", nil))
		return
	}
	if err := h.Store.SetSimPhone(c, simID, phone, service.CarrierOf(phone)); err != nil {
		c.JSON(http.StatusInternalServerError, Err("保存失败"))
		return
	}
	_ = h.Store.InsertAudit(c, getAdminID(c), "set_sim_phone", "sim", &simID, nil, gin.H{"phone": phone}, c.ClientIP())
	c.JSON(http.StatusOK, OK(nil))
}

var phonePattern = regexp.MustCompile(`^\+?\d{5,20}$`)
