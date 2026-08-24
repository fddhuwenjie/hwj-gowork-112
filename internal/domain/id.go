package domain

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

// NewID 生成可按创建时间排序的实体主键：
// 前缀_UTC时间戳(纳秒)-随机后缀，字典序与时间序一致，
// 从而支持以 id 为游标的稳定分页。
func NewID(prefix string, now time.Time) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return fmt.Sprintf("%s_%s-%s",
		prefix,
		now.UTC().Format("20060102150405.000000000"),
		hex.EncodeToString(b[:]),
	)
}
