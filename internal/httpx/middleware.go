package httpx

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"sudao/internal/apperr"
	"sudao/internal/logx"
)

// recorder 包装 ResponseWriter 以记录状态码与响应体（幂等重放与请求日志使用）。
type recorder struct {
	http.ResponseWriter
	status int
	body   []byte
}

// WriteHeader 记录状态码。
func (rc *recorder) WriteHeader(status int) {
	rc.status = status
	rc.ResponseWriter.WriteHeader(status)
}

// Write 记录响应体。
func (rc *recorder) Write(b []byte) (int, error) {
	if rc.status == 0 {
		rc.status = http.StatusOK
	}
	rc.body = append(rc.body, b...)
	return rc.ResponseWriter.Write(b)
}

// Flush 实现 http.Flusher 透传。
func (rc *recorder) Flush() {
	if f, ok := rc.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Hijack 实现 http.Hijacker 透传。
func (rc *recorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := rc.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, http.ErrNotSupported
}

// ctxKey 为上下文键类型。
type ctxKey string

// ridKey 为请求 ID 的上下文键。
const ridKey ctxKey = "request_id"

// RequestID 中间件：注入或透传 X-Request-Id。
func RequestID(next Handler) Handler {
	return func(w http.ResponseWriter, r *http.Request) error {
		id := r.Header.Get("X-Request-Id")
		if id == "" {
			var b [8]byte
			_, _ = rand.Read(b[:])
			id = "req-" + hex.EncodeToString(b[:])
		}
		w.Header().Set("X-Request-Id", id)
		ctx := context.WithValue(r.Context(), ridKey, id)
		return next(w, r.WithContext(ctx))
	}
}

// GetRequestID 从请求上下文读取请求 ID。
func GetRequestID(r *http.Request) string {
	if id, ok := r.Context().Value(ridKey).(string); ok {
		return id
	}
	return ""
}

// Logging 中间件：输出结构化请求日志。
func Logging(log *slog.Logger) Middleware {
	return func(next Handler) Handler {
		return func(w http.ResponseWriter, r *http.Request) error {
			start := time.Now()
			rc := &recorder{ResponseWriter: w}
			err := next(rc, r)
			status := rc.status
			if status == 0 {
				status = http.StatusOK
			}
			log.Info("http 请求",
				logx.FieldRequestID, GetRequestID(r),
				logx.FieldMethod, r.Method,
				logx.FieldPath, r.URL.Path,
				logx.FieldStatus, status,
				logx.FieldDuration, time.Since(start).Milliseconds(),
				logx.FieldRemote, r.RemoteAddr,
			)
			return err
		}
	}
}

// Recover 中间件：捕获 handler panic 并转为 500。
func Recover(log *slog.Logger) Middleware {
	return func(next Handler) Handler {
		return func(w http.ResponseWriter, r *http.Request) (err error) {
			defer func() {
				if p := recover(); p != nil {
					log.Error("http handler panic",
						logx.FieldRequestID, GetRequestID(r),
						"panic", p,
					)
					err = apperr.Internal(errors.New("handler panic"))
				}
			}()
			return next(w, r)
		}
	}
}
