package config

import (
	"os"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

type Config struct {
	Listen   string       `yaml:"listen"`
	DB       DBConfig     `yaml:"db"`
	JWT      JWT          `yaml:"jwt"`
	Defaults Defaults     `yaml:"defaults"`
	Parser   ParserConfig `yaml:"parser"`
}

type ParserConfig struct {
	Proxies []string `yaml:"proxies"`
}

type DBConfig struct {
	Host     string `yaml:"host"`
	Port     int    `yaml:"port"`
	Name     string `yaml:"name"`
	User     string `yaml:"user"`
	Password string `yaml:"password"`
	MaxConns int    `yaml:"max_conns"`
}

type JWT struct {
	Secret            string `yaml:"secret"`
	ExpireHours       int    `yaml:"expire_hours"`
	ClientExpireHours int    `yaml:"client_expire_hours"`
}

type Defaults struct {
	TaskExpireMinutes       int `yaml:"task_expire_minutes"`
	AckTimeoutSeconds       int `yaml:"ack_timeout_seconds"`
	VerifyTimeoutSeconds    int `yaml:"verify_timeout_seconds"`
	MaxRetry                int `yaml:"max_retry"`
	SimDailyLimit           int `yaml:"sim_daily_limit"`
	SimTotalLimit           int `yaml:"sim_total_limit"`
	SendIntervalSeconds     int `yaml:"send_interval_seconds"`
	FuseThreshold           int `yaml:"fuse_threshold"`
	FuseDurationMinutes     int `yaml:"fuse_duration_minutes"`
	HeartbeatTimeoutSeconds int `yaml:"heartbeat_timeout_seconds"`
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := &Config{}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, err
	}
	overrideFromEnv(cfg)
	setDefaults(cfg)
	return cfg, nil
}

func overrideFromEnv(c *Config) {
	if v := os.Getenv("LISTEN"); v != "" {
		c.Listen = v
	}
	if v := os.Getenv("DB_HOST"); v != "" {
		c.DB.Host = v
	}
	if v := os.Getenv("DB_PORT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			c.DB.Port = n
		}
	}
	if v := os.Getenv("DB_NAME"); v != "" {
		c.DB.Name = v
	}
	if v := os.Getenv("DB_USER"); v != "" {
		c.DB.User = v
	}
	if v := os.Getenv("DB_PASSWORD"); v != "" {
		c.DB.Password = v
	}
	if v := os.Getenv("JWT_SECRET"); v != "" {
		c.JWT.Secret = v
	}
	if v := os.Getenv("PARSER_PROXIES"); v != "" {
		c.Parser.Proxies = splitNonEmpty(v)
	} else if v := os.Getenv("PARSER_PROXY"); v != "" {
		c.Parser.Proxies = splitNonEmpty(v)
	}
}

func splitNonEmpty(raw string) []string {
	var out []string
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' }) {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func setDefaults(c *Config) {
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.DB.Port == 0 {
		c.DB.Port = 5432
	}
	if c.DB.MaxConns == 0 {
		c.DB.MaxConns = 20
	}
	if c.JWT.ExpireHours == 0 {
		c.JWT.ExpireHours = 72
	}
	if c.JWT.ClientExpireHours == 0 {
		c.JWT.ClientExpireHours = 24
	}
	d := &c.Defaults
	if d.TaskExpireMinutes == 0 {
		d.TaskExpireMinutes = 5
	}
	if d.AckTimeoutSeconds == 0 {
		d.AckTimeoutSeconds = 20
	}
	if d.VerifyTimeoutSeconds == 0 {
		d.VerifyTimeoutSeconds = 300
	}
	if d.MaxRetry == 0 {
		d.MaxRetry = 2
	}
	if d.SimDailyLimit == 0 {
		d.SimDailyLimit = 100
	}
	if d.SendIntervalSeconds == 0 {
		d.SendIntervalSeconds = 60
	}
	if d.FuseThreshold == 0 {
		d.FuseThreshold = 3
	}
	if d.FuseDurationMinutes == 0 {
		d.FuseDurationMinutes = 30
	}
	if d.HeartbeatTimeoutSeconds == 0 {
		d.HeartbeatTimeoutSeconds = 90
	}
}
