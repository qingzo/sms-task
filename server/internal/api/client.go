package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"qr-task2/internal/model"
	"qr-task2/internal/service"
	"qr-task2/internal/store"
)

type ClientHandler struct {
	Store   *store.Store
	Auth    *service.AuthService
	TaskSvc *service.TaskService
	Cfg     *service.AppConfig
}

func (h *ClientHandler) Login(c *gin.Context) {
	var req struct {
		Code string `json:"code" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("请输入卡密"))
		return
	}
	code := strings.TrimSpace(strings.ToUpper(req.Code))
	card, err := h.Store.GetCardByCode(c, code)
	if err != nil {
		c.JSON(http.StatusOK, R(404, "卡密不存在", nil))
		return
	}
	if card.Status == "disabled" {
		c.JSON(http.StatusOK, R(403, "卡密已停用，请联系管理员", nil))
		return
	}
	if card.Status == "expired" || (card.ExpiresAt != nil && card.ExpiresAt.Before(time.Now())) {
		c.JSON(http.StatusOK, R(403, "卡密已过期，请联系管理员", nil))
		return
	}
	token, err := h.Auth.GenerateClientToken(strconv.FormatInt(card.ID, 10))
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("生成token失败"))
		return
	}
	c.JSON(http.StatusOK, OK(gin.H{
		"token":     token,
		"card":      card,
		"remaining": card.Available(),
	}))
}

func (h *ClientHandler) Me(c *gin.Context) {
	cardID := getCardID(c)
	card, err := h.Store.GetCardByID(c, cardID)
	if err != nil {
		c.JSON(http.StatusOK, R(404, "卡密不存在", nil))
		return
	}
	c.JSON(http.StatusOK, OK(gin.H{
		"card":      card,
		"remaining": card.Available(),
	}))
}

func (h *ClientHandler) SubmitTasks(c *gin.Context) {
	var req struct {
		URLs           []string `json:"urls" binding:"required"`
		IdempotencyKey string   `json:"idempotency_key"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, Err("请提供链接"))
		return
	}
	// Filter empty lines
	var urls []string
	for _, u := range req.URLs {
		u = strings.TrimSpace(u)
		if u != "" {
			urls = append(urls, u)
		}
	}
	if len(urls) == 0 {
		c.JSON(http.StatusBadRequest, Err("链接不能为空"))
		return
	}
	if len(urls) > 100 {
		c.JSON(http.StatusBadRequest, Err("单次最多提交100条"))
		return
	}

	cardID := getCardID(c)
	// Check balance
	card, err := h.Store.GetCardByID(c, cardID)
	if err != nil {
		c.JSON(http.StatusOK, R(404, "卡密不存在", nil))
		return
	}
	if card.Available() < len(urls) {
		c.JSON(http.StatusOK, R(400, fmt.Sprintf("余额不足：剩余 %d 次，本次需要 %d 次", card.Available(), len(urls)),
			gin.H{"remaining": card.Available(), "required": len(urls)}))
		return
	}

	ids, err := h.TaskSvc.SubmitTasks(c, cardID, urls)
	if errors.Is(err, service.ErrInsufficient) {
		c.JSON(http.StatusOK, R(400, "余额不足或卡密已失效", nil))
		return
	}
	if err != nil {
		c.JSON(http.StatusOK, R(500, "提交失败，请稍后重试", nil))
		return
	}
	c.JSON(http.StatusOK, OK(gin.H{"task_ids": ids, "count": len(ids)}))
}

func (h *ClientHandler) ListTasks(c *gin.Context) {
	cardID := getCardID(c)
	page := parsePage(c)
	status := c.Query("status")
	result, err := h.Store.ListClientTasks(c, cardID, page, status)
	if err != nil {
		c.JSON(http.StatusInternalServerError, Err("查询失败"))
		return
	}
	c.JSON(http.StatusOK, OK(result))
}

func (h *ClientHandler) GetTask(c *gin.Context) {
	cardID := getCardID(c)
	taskID, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	task, err := h.Store.GetTaskByID(c, taskID)
	if err != nil {
		c.JSON(http.StatusOK, R(404, "任务不存在", nil))
		return
	}
	if task.CardID != cardID {
		c.JSON(http.StatusOK, R(403, "无权查看", nil))
		return
	}
	events, _ := h.Store.GetTaskEvents(c, taskID)
	c.JSON(http.StatusOK, OK(gin.H{"task": task, "events": events}))
}

func parsePage(c *gin.Context) model.Page {
	p, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	s, _ := strconv.Atoi(c.DefaultQuery("size", "20"))
	return model.Page{Page: p, Size: s}
}
