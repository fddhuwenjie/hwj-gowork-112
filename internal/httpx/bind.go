package httpx

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"

	"sudao/internal/apperr"
	"sudao/internal/clock"
	"sudao/internal/repo"
)

// DecodeJSON 解析请求 JSON 体；空体与非对象 JSON 均报错。
func DecodeJSON(r *http.Request, v any) error {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return apperr.Validation("读取请求体失败")
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return apperr.Validation("请求体不能为空")
	}
	if err := json.Unmarshal(body, v); err != nil {
		return apperr.Validation("请求体不是合法 JSON: " + err.Error())
	}
	return nil
}

// Actor 从 X-Actor 请求头读取操作者，缺省为 anonymous。
func Actor(r *http.Request) string {
	if a := r.Header.Get("X-Actor"); a != "" {
		return a
	}
	return "anonymous"
}

// Idempotency 中间件：对携带 Idempotency-Key 请求头的 POST 请求做通用幂等。
// 同一 endpoint+key 首次执行后缓存响应；重复请求若请求体一致则原样重放，
// 若请求体不同则返回幂等键冲突。
func Idempotency(db *sql.DB, c clock.Clock) Middleware {
	return func(next Handler) Handler {
		return func(w http.ResponseWriter, r *http.Request) error {
			key := r.Header.Get("Idempotency-Key")
			if key == "" || r.Method != http.MethodPost {
				return next(w, r)
			}
			endpoint := r.Method + " " + r.URL.Path
			body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
			if err != nil {
				return apperr.Validation("读取请求体失败")
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			sum := sha256.Sum256(body)
			hash := hex.EncodeToString(sum[:])
			existing, err := repo.Idems.Get(r.Context(), db, endpoint, key)
			if err == nil {
				if existing.RequestHash != hash {
					return apperr.IdemConflict(key)
				}
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.Header().Set("X-Idempotent-Replay", "true")
				w.WriteHeader(existing.StatusCode)
				_, _ = w.Write([]byte(existing.Response))
				return nil
			}
			if !repo.IsNoRows(err) {
				return apperr.Internal(err)
			}
			rc := &recorder{ResponseWriter: w}
			if err := next(rc, r); err != nil {
				return err
			}
			status := rc.status
			if status == 0 {
				status = http.StatusOK
			}
			if status < 500 {
				now := c.Now()
				if err := repo.Idems.Insert(r.Context(), db, repo.IdemRecord{
					Endpoint: endpoint, Key: key, RequestHash: hash,
					Response: string(rc.body), StatusCode: status,
					CreatedAt: repo.FmtTime(now),
				}); err != nil {
					return apperr.Internal(err)
				}
			}
			return nil
		}
	}
}
