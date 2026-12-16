package model

import (
	"encoding/json"
	"time"
)

// ---------- Admin ----------

type Admin struct {
	ID           int64      `json:"id"`
	Username     string     `json:"username"`
	PasswordHash string     `json:"-"`
	Role         string     `json:"role"`
	Status       string     `json:"status"`
	LastLoginAt  *time.Time `json:"last_login_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// ---------- Card ----------

type Card struct {
	ID        int64      `json:"id"`
	Code      string     `json:"code"`
	Total     int        `json:"total"`
	Used      int        `json:"used"`
	Frozen    int        `json:"frozen"`
	Status    string     `json:"status"`
	ExpiresAt *time.Time `json:"expires_at"`
	BatchNo   string     `json:"batch_no"`
	Remark    string     `json:"remark"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

func (c *Card) Available() int {
	return c.Total - c.Used - c.Frozen
}

type CardLedger struct {
	ID           int64     `json:"id"`
	CardID       int64     `json:"card_id"`
	Type         string    `json:"type"` // freeze, settle, release, recharge, adjust
	Delta        int       `json:"delta"`
	BalanceAfter int       `json:"balance_after"`
	TaskID       *int64    `json:"task_id"`
	OperatorType string    `json:"operator_type"`
	OperatorID   *int64    `json:"operator_id"`
	Remark       string    `json:"remark"`
	CreatedAt    time.Time `json:"created_at"`
}

// ---------- Task ----------

const (
	TaskPending   = "pending"
	TaskQueued    = "queued"
	TaskAssigned  = "assigned"
	TaskSending   = "sending"
	TaskVerifying = "verifying"
	TaskSuccess   = "success"
	TaskFailed    = "failed"
	TaskExpired   = "expired"
	TaskCancelled = "cancelled"
)

var taskStatusLabels = map[string]string{
	TaskPending: "待解析", TaskQueued: "排队中", TaskAssigned: "已派发", TaskSending: "发送中",
	TaskVerifying: "验证中", TaskSuccess: "成功", TaskFailed: "失败", TaskExpired: "已过期", TaskCancelled: "已取消",
}

func TaskStatusLabel(s string) string {
	if l, ok := taskStatusLabels[s]; ok {
		return l
	}
	return s
}

type Task struct {
	ID             int64      `json:"id"`
	TaskNo         string     `json:"task_no"`
	CardID         int64      `json:"card_id"`
	SourceURL      string     `json:"source_url"`
	TargetPhone    string     `json:"target_phone"`
	Content        string     `json:"content"`
	Status         string     `json:"status"`
	Priority       int        `json:"priority"`
	SimID          *int64     `json:"sim_id"`
	DeviceID       *int64     `json:"device_id"`
	Attempt        int        `json:"attempt"`
	MaxRetry       int        `json:"max_retry"`
	ExpireAt       *time.Time `json:"expire_at"`
	LeaseUntil     *time.Time `json:"lease_until"`
	FinishedAt     *time.Time `json:"finished_at"`
	FailReason     string     `json:"fail_reason"`
	IdempotencyKey string     `json:"idempotency_key,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
	UpdatedAt      time.Time  `json:"updated_at"`

	// Display names joined in list and detail queries
	CardCode   string `json:"card_code"`
	DeviceName string `json:"device_name"`
	SimPhone   string `json:"sim_phone"`
}

type TaskEvent struct {
	ID         int64            `json:"id"`
	TaskID     int64            `json:"task_id"`
	FromStatus string           `json:"from_status"`
	ToStatus   string           `json:"to_status"`
	ActorType  string           `json:"actor_type"`
	ActorID    *int64           `json:"actor_id"`
	SimID      *int64           `json:"sim_id"`
	DeviceID   *int64           `json:"device_id"`
	Detail     *json.RawMessage `json:"detail"`
	CreatedAt  time.Time        `json:"created_at"`
}

// ---------- Device ----------

type Device struct {
	ID              int64            `json:"id"`
	Name            string           `json:"name"`
	RegCode         string           `json:"reg_code,omitempty"`
	TokenHash       string           `json:"-"`
	Status          string           `json:"status"`
	LastHeartbeatAt *time.Time       `json:"last_heartbeat_at"`
	AppVersion      string           `json:"app_version"`
	IP              string           `json:"ip"`
	Meta            *json.RawMessage `json:"meta"`
	CreatedAt       time.Time        `json:"created_at"`
	UpdatedAt       time.Time        `json:"updated_at"`
}

// Enrollment is a phone asking to join; an admin approves or rejects it.
type Enrollment struct {
	ID         int64     `json:"id"`
	DeviceKey  string    `json:"-"`
	PairCode   string    `json:"pair_code"`
	Model      string    `json:"model"`
	AppVersion string    `json:"app_version"`
	IP         string    `json:"ip"`
	Status     string    `json:"status"` // pending, approved, rejected
	DeviceID   *int64    `json:"device_id"`
	LastSeenAt time.Time `json:"last_seen_at"`
	CreatedAt  time.Time `json:"created_at"`
}

type Sim struct {
	ID          int64  `json:"id"`
	DeviceID    int64  `json:"device_id"`
	Slot        int    `json:"slot"`
	PhoneNumber string `json:"phone_number"`
	ICCID       string `json:"iccid"`
	Carrier     string `json:"carrier"`
	Status      string `json:"status"` // active, disabled, fused
	// NoService: the phone reports the card is not registered on any network; it gets no tasks.
	NoService bool `json:"no_service"`
	// TotalLimit and DailyLimit are the limits in effect: the card's own value
	// when set individually (TotalCustom/DailyCustom), otherwise the default.
	TotalLimit  int        `json:"total_limit"`
	TotalCustom bool       `json:"total_custom"`
	DailyCustom bool       `json:"daily_custom"`
	TotalSent   int        `json:"total_sent"`
	DailyLimit  int        `json:"daily_limit"`
	SentToday   int        `json:"sent_today"`
	FailStreak  int        `json:"fail_streak"`
	LastSentAt  *time.Time `json:"last_sent_at"`
	CoolUntil   *time.Time `json:"cool_until"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

type SimDailyStat struct {
	ID      int64     `json:"id"`
	SimID   int64     `json:"sim_id"`
	Date    time.Time `json:"date"`
	Sent    int       `json:"sent"`
	Success int       `json:"success"`
	Failed  int       `json:"failed"`
}

type DeviceEvent struct {
	ID        int64            `json:"id"`
	DeviceID  int64            `json:"device_id"`
	SimID     *int64           `json:"sim_id"`
	Type      string           `json:"type"`
	Detail    *json.RawMessage `json:"detail"`
	CreatedAt time.Time        `json:"created_at"`
}

// ---------- Settings ----------

type Setting struct {
	Key       string          `json:"key"`
	Value     json.RawMessage `json:"value"`
	UpdatedBy *int64          `json:"updated_by"`
	UpdatedAt time.Time       `json:"updated_at"`
}

// ---------- Audit ----------

type AuditLog struct {
	ID         int64            `json:"id"`
	AdminID    *int64           `json:"admin_id"`
	Action     string           `json:"action"`
	TargetType string           `json:"target_type"`
	TargetID   *int64           `json:"target_id"`
	BeforeData *json.RawMessage `json:"before_data"`
	AfterData  *json.RawMessage `json:"after_data"`
	IP         string           `json:"ip"`
	CreatedAt  time.Time        `json:"created_at"`
}

type ParserLog struct {
	ID         int64     `json:"id"`
	TaskID     int64     `json:"task_id"`
	TaskNo     string    `json:"task_no,omitempty"`
	Step       string    `json:"step"`
	Attempt    int       `json:"attempt"`
	Proxy      string    `json:"proxy"`
	HTTPStatus int       `json:"http_status"`
	LatencyMs  int       `json:"latency_ms"`
	Payload    string    `json:"payload"`
	Error      string    `json:"error"`
	CreatedAt  time.Time `json:"created_at"`
}

// ---------- Dashboard ----------

type DashboardStats struct {
	TodayTasks    int     `json:"today_tasks"`
	SuccessRate   float64 `json:"success_rate"`
	OnlineDevices int     `json:"online_devices"`
	TotalDevices  int     `json:"total_devices"`
	AvailableSims int     `json:"available_sims"`
	TotalSims     int     `json:"total_sims"`
	QueuedTasks   int     `json:"queued_tasks"`
	// Phones waiting for an admin to approve them
	WaitingDevices int `json:"waiting_devices"`
}

type HourStat struct {
	Hour  int `json:"hour"`
	Count int `json:"count"`
}

type FailReason struct {
	Reason string `json:"reason"`
	Count  int    `json:"count"`
}

// ---------- Pagination ----------

type Page struct {
	Page int `json:"page"`
	Size int `json:"size"`
}

func (p *Page) Offset() int {
	if p.Page < 1 {
		p.Page = 1
	}
	if p.Size < 1 {
		p.Size = 20
	}
	if p.Size > 100 {
		p.Size = 100
	}
	return (p.Page - 1) * p.Size
}

type PageResult[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
	Page  int   `json:"page"`
	Size  int   `json:"size"`
}
