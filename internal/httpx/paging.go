package httpx

import (
	"net/http"
	"strconv"

	"sudao/internal/apperr"
)

// 默认与最大分页大小。
const (
	DefaultLimit = 20
	MaxLimit     = 100
)

// ParsePage 解析稳定分页参数：
// cursor 为上一页返回的 next_cursor（实体 id），limit 默认 20、最大 100。
func ParsePage(r *http.Request) (cursor string, limit int, err error) {
	cursor = r.URL.Query().Get("cursor")
	limit = DefaultLimit
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, convErr := strconv.Atoi(raw)
		if convErr != nil || n < 1 || n > MaxLimit {
			return "", 0, apperr.Validationf("limit 必须为 1..%d 的整数", MaxLimit)
		}
		limit = n
	}
	return cursor, limit, nil
}

// QueryString 读取查询字符串参数。
func QueryString(r *http.Request, name string) string {
	return r.URL.Query().Get(name)
}

// QueryInt 解析整型查询参数，缺省或非法时返回错误。
func QueryInt(r *http.Request, name string, fallback int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, apperr.Validationf("查询参数 %s 必须为整数", name)
	}
	return n, nil
}
