// Package domain 定义高山索道风雪监测与运营复开领域的核心实体、
// 状态机与领域规则。该层不依赖任何存储与 HTTP 细节。
package domain

import "time"

// LineStatus 为索道线路状态。
type LineStatus string

const (
	LineDraft     LineStatus = "draft"     // 建档草稿
	LineActive    LineStatus = "active"    // 已投入运营
	LineSuspended LineStatus = "suspended" // 暂停运营
)

// SectionStatus 为支架区段状态。
type SectionStatus string

const (
	SectionNormal       SectionStatus = "normal"       // 正常
	SectionIsolated     SectionStatus = "isolated"     // 检修隔离中
	SectionDecommission SectionStatus = "decommission" // 退役
)

// DeviceStatus 为驱动站设备状态。
type DeviceStatus string

const (
	DeviceNormal      DeviceStatus = "normal"      // 正常
	DeviceFault       DeviceStatus = "fault"       // 故障
	DeviceMaintenance DeviceStatus = "maintenance" // 检修中
)

// StationKind 为驱动站类型。
type StationKind string

const (
	StationDrive  StationKind = "drive"  // 驱动站
	StationReturn StationKind = "return" // 迂回站
)

// RuleStatus 为风雪规则版本状态。
type RuleStatus string

const (
	RuleDraft    RuleStatus = "draft"    // 草稿
	RuleEnabled  RuleStatus = "enabled"  // 已启用（每条线路至多一个）
	RuleDisabled RuleStatus = "disabled" // 已停用
)

// WindowStatus 为运行窗口状态。
type WindowStatus string

const (
	WindowPlanned        WindowStatus = "planned"         // 已计划
	WindowOpen           WindowStatus = "open"            // 运营中
	WindowClosed         WindowStatus = "closed"          // 正常关闭
	WindowAbnormalClosed WindowStatus = "abnormal_closed" // 异常关闭
	WindowCancelled      WindowStatus = "cancelled"       // 已取消
)

// WorkOrderStatus 为检修工单状态。
type WorkOrderStatus string

const (
	OrderIsolated   WorkOrderStatus = "isolated"    // 已隔离待检
	OrderInProgress WorkOrderStatus = "in_progress" // 检修中
	OrderDone       WorkOrderStatus = "done"        // 已完成
	OrderTimeout    WorkOrderStatus = "timeout"     // 超期未完成
	OrderCancelled  WorkOrderStatus = "cancelled"   // 已取消
)

// RoundKind 为巡检轮次类型。
type RoundKind string

const (
	RoundRoutine RoundKind = "routine" // 例行巡检
	RoundRecheck RoundKind = "recheck" // 异常关闭后的关联复检
)

// RoundStatus 为巡检轮次状态。
type RoundStatus string

const (
	RoundOpen   RoundStatus = "open"   // 采集中
	RoundSealed RoundStatus = "sealed" // 已封存（封存后不可再改）
)

// EntryResult 为单区段巡检结论。
type EntryResult string

const (
	EntryPass    EntryResult = "pass"    // 通过
	EntryAnomaly EntryResult = "anomaly" // 发现异常
)

// TestResult 为载荷试验结论。
type TestResult string

const (
	TestPass TestResult = "pass" // 通过
	TestFail TestResult = "fail" // 未通过
)

// PlanStatus 为救援预案状态。
type PlanStatus string

const (
	PlanDraft  PlanStatus = "draft"  // 草稿
	PlanActive PlanStatus = "active" // 已生效
)

// PermitStatus 为复开许可状态。
type PermitStatus string

const (
	PermitPending  PermitStatus = "pending"  // 待复核
	PermitIssued   PermitStatus = "issued"   // 已签发
	PermitExpired  PermitStatus = "expired"  // 已到期
	PermitRejected PermitStatus = "rejected" // 已驳回
)

// AlertLevel 为天气预警等级。
type AlertLevel string

const (
	AlertWarn AlertLevel = "warn" // 预警
	AlertStop AlertLevel = "stop" // 停运级
)

// JobStatus 为后台作业执行记录状态。
type JobStatus string

const (
	JobPending JobStatus = "pending" // 待执行
	JobRunning JobStatus = "running" // 执行中
	JobDone    JobStatus = "done"    // 已成功
	JobFailed  JobStatus = "failed"  // 失败待重试
)

// Line 为索道线路实体。
type Line struct {
	ID     string     `json:"id"`
	Code   string     `json:"code"`
	Name   string     `json:"name"`
	Region string     `json:"region"`
	Status LineStatus `json:"status"`
	// RecheckRequired 为 1 表示存在未消解的异常关闭，只允许建立关联复检轮次。
	RecheckRequired int       `json:"recheck_required"`
	Version         int       `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// Section 为支架区段实体，构成线路支架拓扑。
type Section struct {
	ID        string        `json:"id"`
	LineID    string        `json:"line_id"`
	Seq       int           `json:"seq"`
	TowerFrom string        `json:"tower_from"`
	TowerTo   string        `json:"tower_to"`
	LengthM   float64       `json:"length_m"`
	BaseRisk  int           `json:"base_risk"`
	Status    SectionStatus `json:"status"`
	Version   int           `json:"version"`
	CreatedAt time.Time     `json:"created_at"`
	UpdatedAt time.Time     `json:"updated_at"`
}

// Station 为驱动站/迂回站实体。
type Station struct {
	ID           string       `json:"id"`
	LineID       string       `json:"line_id"`
	Kind         StationKind  `json:"kind"`
	Name         string       `json:"name"`
	DeviceStatus DeviceStatus `json:"device_status"`
	Version      int          `json:"version"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// RuleVersion 为风雪规则版本实体，阈值随版本冻结并写入窗口快照。
type RuleVersion struct {
	ID              string     `json:"id"`
	LineID          string     `json:"line_id"`
	VersionNo       int        `json:"version_no"`
	WindWarnMs      float64    `json:"wind_warn_ms"`
	WindStopMs      float64    `json:"wind_stop_ms"`
	VisibilityWarnM float64    `json:"visibility_warn_m"`
	VisibilityStopM float64    `json:"visibility_stop_m"`
	SnowfallWarnCm  float64    `json:"snowfall_warn_cm"`
	SnowfallStopCm  float64    `json:"snowfall_stop_cm"`
	MaxLoadPct      float64    `json:"max_load_pct"`
	Status          RuleStatus `json:"status"`
	EnabledAt       *time.Time `json:"enabled_at,omitempty"`
	Version         int        `json:"version"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// Observation 为一次气象观测（风速、能见度、积雪）。
type Observation struct {
	ID          string    `json:"id"`
	LineID      string    `json:"line_id"`
	ObservedAt  time.Time `json:"observed_at"`
	ReceivedAt  time.Time `json:"received_at"`
	WindMs      float64   `json:"wind_ms"`
	VisibilityM float64   `json:"visibility_m"`
	SnowfallCm  float64   `json:"snowfall_cm"`
	TempC       float64   `json:"temp_c"`
	// Late 为 true 表示迟到数据：不参与连续恶化统计，且不得改变已完成的复开结论。
	Late      bool      `json:"late"`
	Seq       int64     `json:"seq"`
	CreatedAt time.Time `json:"created_at"`
}

// Window 为运行窗口实体，创建时冻结线路区段、风雪规则与设备状态快照。
type Window struct {
	ID           string       `json:"id"`
	LineID       string       `json:"line_id"`
	PlannedStart time.Time    `json:"planned_start"`
	PlannedEnd   time.Time    `json:"planned_end"`
	Status       WindowStatus `json:"status"`
	Snapshot     Snapshot     `json:"snapshot"`
	CloseReason  string       `json:"close_reason,omitempty"`
	OpenedAt     *time.Time   `json:"opened_at,omitempty"`
	ClosedAt     *time.Time   `json:"closed_at,omitempty"`
	Version      int          `json:"version"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// ShutdownCommand 为停运命令实体，使用幂等键去重。
type ShutdownCommand struct {
	ID             string    `json:"id"`
	LineID         string    `json:"line_id"`
	IdempotencyKey string    `json:"idempotency_key"`
	Reason         string    `json:"reason"`
	CreatedAt      time.Time `json:"created_at"`
}

// Lockout 为停运封锁实体，active 期间禁止开窗与检修冲突操作。
type Lockout struct {
	ID         string     `json:"id"`
	LineID     string     `json:"line_id"`
	CommandID  string     `json:"command_id"`
	Active     bool       `json:"active"`
	ReleasedAt *time.Time `json:"released_at,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
}

// WorkOrder 为检修工单实体，覆盖若干支架区段并占用检修班组资源。
type WorkOrder struct {
	ID         string          `json:"id"`
	LineID     string          `json:"line_id"`
	LockoutID  string          `json:"lockout_id,omitempty"`
	Title      string          `json:"title"`
	SectionIDs []string        `json:"section_ids"`
	Crew       string          `json:"crew"`
	Status     WorkOrderStatus `json:"status"`
	DeadlineAt time.Time       `json:"deadline_at"`
	StartedAt  *time.Time      `json:"started_at,omitempty"`
	FinishedAt *time.Time      `json:"finished_at,omitempty"`
	Version    int             `json:"version"`
	CreatedAt  time.Time       `json:"created_at"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

// InspectionRound 为钢索巡检轮次实体。
type InspectionRound struct {
	ID            string      `json:"id"`
	LineID        string      `json:"line_id"`
	Kind          RoundKind   `json:"kind"`
	LinkedRoundID string      `json:"linked_round_id,omitempty"`
	Status        RoundStatus `json:"status"`
	SealedAt      *time.Time  `json:"sealed_at,omitempty"`
	Version       int         `json:"version"`
	CreatedAt     time.Time   `json:"created_at"`
	UpdatedAt     time.Time   `json:"updated_at"`
}

// InspectionEntry 为巡检轮次内单个区段的巡检记录。
type InspectionEntry struct {
	ID        string      `json:"id"`
	RoundID   string      `json:"round_id"`
	SectionID string      `json:"section_id"`
	Result    EntryResult `json:"result"`
	Note      string      `json:"note,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

// Anomaly 为巡检封存时生成的异常记录。
type Anomaly struct {
	ID          string    `json:"id"`
	RoundID     string    `json:"round_id"`
	LineID      string    `json:"line_id"`
	SectionID   string    `json:"section_id"`
	Severity    string    `json:"severity"`
	WorkOrderID string    `json:"work_order_id,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// LoadTest 为载荷试验实体。
type LoadTest struct {
	ID          string     `json:"id"`
	LineID      string     `json:"line_id"`
	WorkOrderID string     `json:"work_order_id,omitempty"`
	LoadPct     float64    `json:"load_pct"`
	Result      TestResult `json:"result"`
	TestedAt    time.Time  `json:"tested_at"`
	CreatedAt   time.Time  `json:"created_at"`
}

// RescuePlan 为救援预案实体。
type RescuePlan struct {
	ID        string     `json:"id"`
	LineID    string     `json:"line_id"`
	Name      string     `json:"name"`
	Resources []string   `json:"resources"`
	Status    PlanStatus `json:"status"`
	Version   int        `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// RescueConfirmation 为救援资源确认记录。
type RescueConfirmation struct {
	ID          string    `json:"id"`
	PlanID      string    `json:"plan_id"`
	LineID      string    `json:"line_id"`
	ConfirmedBy string    `json:"confirmed_by"`
	Note        string    `json:"note,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

// Permit 为复开许可实体，conditions 为复核时刻的条件快照，
// 签发后不再因迟到气象数据而改变。
type Permit struct {
	ID             string           `json:"id"`
	LineID         string           `json:"line_id"`
	LoadTestID     string           `json:"load_test_id,omitempty"`
	RoundID        string           `json:"round_id,omitempty"`
	ConfirmationID string           `json:"confirmation_id,omitempty"`
	Status         PermitStatus     `json:"status"`
	Conditions     PermitConditions `json:"conditions"`
	IssuedAt       *time.Time       `json:"issued_at,omitempty"`
	ExpiresAt      *time.Time       `json:"expires_at,omitempty"`
	Version        int              `json:"version"`
	CreatedAt      time.Time        `json:"created_at"`
	UpdatedAt      time.Time        `json:"updated_at"`
}

// Alert 为天气/运维预警记录。
type Alert struct {
	ID        string     `json:"id"`
	LineID    string     `json:"line_id"`
	Kind      string     `json:"kind"`
	Level     AlertLevel `json:"level"`
	Message   string     `json:"message"`
	CreatedAt time.Time  `json:"created_at"`
}

// AuditEvent 为审计事件。
type AuditEvent struct {
	ID        string    `json:"id"`
	Entity    string    `json:"entity"`
	EntityID  string    `json:"entity_id"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor"`
	Payload   string    `json:"payload"`
	CreatedAt time.Time `json:"created_at"`
}

// JobRun 为后台作业执行记录，持久化以支持失败重试与重启恢复。
type JobRun struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Status      JobStatus `json:"status"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	LastError   string    `json:"last_error,omitempty"`
	RunAfter    time.Time `json:"run_after"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}
