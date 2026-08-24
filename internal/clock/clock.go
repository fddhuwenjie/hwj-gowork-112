// Package clock 提供可注入时钟，领域逻辑与后台作业全部通过该接口取时，
// 测试可使用 Manual 时钟精确控制时间，从而覆盖风雪时间边界与到期语义。
package clock

import (
	"sync"
	"time"
)

// Clock 为时钟抽象接口。
type Clock interface {
	Now() time.Time
}

// Real 为真实系统时钟，统一返回 UTC 时间。
type Real struct{}

// Now 返回当前 UTC 时间。
func (Real) Now() time.Time { return time.Now().UTC() }

// Manual 为可手动推进的测试时钟，线程安全。
type Manual struct {
	mu sync.Mutex
	t  time.Time
}

// NewManual 创建以 start 为起点的手动时钟。
func NewManual(start time.Time) *Manual {
	return &Manual{t: start.UTC()}
}

// Now 返回手动时钟当前时间。
func (m *Manual) Now() time.Time {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.t
}

// Set 将时钟直接设置为 t。
func (m *Manual) Set(t time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t = t.UTC()
}

// Add 将时钟向前推进 d。
func (m *Manual) Add(d time.Duration) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.t = m.t.Add(d)
}
