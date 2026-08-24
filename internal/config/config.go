// Package config 负责从环境变量加载服务配置。
// 所有配置均有默认值，便于本地开发与容器内无网络运行。
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config 汇总服务运行所需的全部配置项。
type Config struct {
	// Port 为 HTTP 监听端口，来自环境变量 PORT。
	Port int
	// DBPath 为 SQLite 数据库文件路径，来自环境变量 DB_PATH，禁止使用 :memory:。
	DBPath string
	// ObsMaxGap 为运行窗口内风速与能见度观测允许的最大间隔，超出即视为数据不连续。
	ObsMaxGap time.Duration
	// ObsLateAfter 为观测数据迟到阈值：接收时间晚于观测时间该时长即标记为迟到。
	ObsLateAfter time.Duration
	// PermitTTL 为复开许可签发后的有效期。
	PermitTTL time.Duration
	// JobInterval 为后台作业调度器的扫描周期。
	JobInterval time.Duration
	// JobRetryBackoff 为失败作业的基础重试退避时长（按次数线性放大）。
	JobRetryBackoff time.Duration
	// JobMaxAttempts 为失败作业的最大执行次数。
	JobMaxAttempts int
	// WindowExpireLead 为运营窗口临期判定的提前量。
	WindowExpireLead time.Duration
	// AlertDedupe 为同类天气预警的去重时间窗。
	AlertDedupe time.Duration
	// ShutdownGrace 为优雅关闭的最长等待时长。
	ShutdownGrace time.Duration
}

// Load 从环境变量读取配置，缺省时使用默认值。
func Load() (Config, error) {
	cfg := Config{
		Port:             envInt("PORT", 8080),
		DBPath:           envStr("DB_PATH", "data/sudao.db"),
		ObsMaxGap:        envDur("OBS_MAX_GAP_MINUTES", 10*time.Minute),
		ObsLateAfter:     envDur("OBS_LATE_AFTER_MINUTES", 30*time.Minute),
		PermitTTL:        envDur("PERMIT_TTL_HOURS", 24*time.Hour),
		JobInterval:      envDur("JOB_INTERVAL_SECONDS", 5*time.Second),
		JobRetryBackoff:  envDur("JOB_RETRY_BACKOFF_SECONDS", 30*time.Second),
		JobMaxAttempts:   envInt("JOB_MAX_ATTEMPTS", 5),
		WindowExpireLead: envDur("WINDOW_EXPIRE_LEAD_MINUTES", 30*time.Minute),
		AlertDedupe:      envDur("ALERT_DEDUPE_MINUTES", 30*time.Minute),
		ShutdownGrace:    envDur("SHUTDOWN_GRACE_SECONDS", 10*time.Second),
	}
	if cfg.Port <= 0 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("非法端口: %d", cfg.Port)
	}
	if cfg.DBPath == "" || cfg.DBPath == ":memory:" {
		return Config{}, fmt.Errorf("DB_PATH 必须指向真实文件，禁止使用 :memory:")
	}
	if cfg.JobMaxAttempts <= 0 {
		return Config{}, fmt.Errorf("JOB_MAX_ATTEMPTS 必须为正数")
	}
	return cfg, nil
}

// envStr 读取字符串环境变量，缺省返回 fallback。
func envStr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

// envInt 读取整型环境变量，缺省返回 fallback。
// 数值类环境变量统一按“每单位 1”解释：带 *_SECONDS 的按秒、*_MINUTES 的按分钟、*_HOURS 的按小时。
func envInt(key string, fallback int) int {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return n
}

// envDur 读取时长环境变量，unit 为单个计数对应的时长单位。
// 例如 OBS_MAX_GAP_MINUTES=15 表示 15 分钟。
func envDur(key string, fallback time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return fallback
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		return fallback
	}
	switch {
	case len(key) >= 7 && key[len(key)-7:] == "_MINUTES":
		return time.Duration(n) * time.Minute
	case len(key) >= 6 && key[len(key)-6:] == "_HOURS":
		return time.Duration(n) * time.Hour
	default:
		return time.Duration(n) * time.Second
	}
}
