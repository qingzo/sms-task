package service

import (
	"context"
	"encoding/json"
	"sync/atomic"
	"time"

	"qr-task2/internal/config"
	"qr-task2/internal/store"
)

// Values is one immutable snapshot of the runtime settings.
type Values struct {
	TaskExpireMinutes       int
	AckTimeoutSeconds       int
	VerifyTimeoutSeconds    int
	MaxRetry                int
	SimDailyLimit           int
	SimTotalLimit           int
	SendIntervalSeconds     int
	FuseThreshold           int
	FuseDurationMinutes     int
	HeartbeatTimeoutSeconds int
	ParserProxies           []string
}

func (v Values) TaskExpire() time.Duration { return time.Duration(v.TaskExpireMinutes) * time.Minute }
func (v Values) AckTimeout() time.Duration { return time.Duration(v.AckTimeoutSeconds) * time.Second }
func (v Values) VerifyTimeout() time.Duration {
	return time.Duration(v.VerifyTimeoutSeconds) * time.Second
}
func (v Values) SendInterval() time.Duration {
	return time.Duration(v.SendIntervalSeconds) * time.Second
}
func (v Values) FuseDuration() time.Duration {
	return time.Duration(v.FuseDurationMinutes) * time.Minute
}
func (v Values) HeartbeatTimeout() time.Duration {
	return time.Duration(v.HeartbeatTimeoutSeconds) * time.Second
}

// AppConfig holds the runtime settings. config.yaml supplies the defaults;
// the settings table overrides them at startup and whenever an admin saves.
// Readers call Get() for a consistent snapshot, so updates are race-free.
type AppConfig struct {
	v atomic.Pointer[Values]
}

func NewAppConfig(d config.Defaults, defaultProxies ...string) *AppConfig {
	c := &AppConfig{}
	proxies := append([]string(nil), defaultProxies...)
	c.v.Store(&Values{
		TaskExpireMinutes:       d.TaskExpireMinutes,
		AckTimeoutSeconds:       d.AckTimeoutSeconds,
		VerifyTimeoutSeconds:    d.VerifyTimeoutSeconds,
		MaxRetry:                d.MaxRetry,
		SimDailyLimit:           d.SimDailyLimit,
		SimTotalLimit:           d.SimTotalLimit,
		SendIntervalSeconds:     d.SendIntervalSeconds,
		FuseThreshold:           d.FuseThreshold,
		FuseDurationMinutes:     d.FuseDurationMinutes,
		HeartbeatTimeoutSeconds: d.HeartbeatTimeoutSeconds,
		ParserProxies:           proxies,
	})
	return c
}

func (c *AppConfig) Get() Values { return *c.v.Load() }

// Apply overlays the given settings keys onto the current snapshot.
func (c *AppConfig) Apply(m map[string]int) {
	next := c.Get()
	fields := map[string]*int{
		"task_expire_minutes":       &next.TaskExpireMinutes,
		"ack_timeout_seconds":       &next.AckTimeoutSeconds,
		"verify_timeout_seconds":    &next.VerifyTimeoutSeconds,
		"max_retry":                 &next.MaxRetry,
		"sim_daily_limit":           &next.SimDailyLimit,
		"sim_total_limit":           &next.SimTotalLimit,
		"send_interval_seconds":     &next.SendIntervalSeconds,
		"fuse_threshold":            &next.FuseThreshold,
		"fuse_duration_minutes":     &next.FuseDurationMinutes,
		"heartbeat_timeout_seconds": &next.HeartbeatTimeoutSeconds,
	}
	for k, val := range m {
		if p, ok := fields[k]; ok {
			*p = val
		}
	}
	c.v.Store(&next)
}

// SetParserProxies replaces the parser proxy pool atomically.
func (c *AppConfig) SetParserProxies(proxies []string) {
	next := c.Get()
	next.ParserProxies = append([]string(nil), proxies...)
	c.v.Store(&next)
}

// Load reads the settings table and applies it.
func (c *AppConfig) Load(ctx context.Context, st *store.Store) error {
	rows, err := st.GetSettings(ctx)
	if err != nil {
		return err
	}
	m := map[string]int{}
	for _, r := range rows {
		if r.Key == "parser_proxies" {
			var list []string
			if json.Unmarshal(r.Value, &list) == nil {
				c.SetParserProxies(list)
			}
			continue
		}
		var n int
		if json.Unmarshal(r.Value, &n) == nil {
			m[r.Key] = n
		}
	}
	c.Apply(m)
	return nil
}
