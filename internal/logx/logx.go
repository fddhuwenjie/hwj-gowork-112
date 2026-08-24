// Package logx 提供基于 log/slog 的结构化 JSON 日志，
// 并定义统一的请求日志字段。
package logx

import (
	"io"
	"log/slog"
	"os"
)

// New 创建输出到标准输出的 JSON 结构化日志器。
func New() *slog.Logger {
	return NewTo(os.Stdout, slog.LevelInfo)
}

// NewTo 按级别创建输出到 w 的 JSON 结构化日志器。
func NewTo(w io.Writer, level slog.Level) *slog.Logger {
	h := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	return slog.New(h)
}

// 请求日志常用字段名。
const (
	FieldRequestID = "request_id"
	FieldMethod    = "method"
	FieldPath      = "path"
	FieldStatus    = "status"
	FieldDuration  = "duration_ms"
	FieldRemote    = "remote"
)
