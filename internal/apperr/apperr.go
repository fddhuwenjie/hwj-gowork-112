// Package apperr 定义统一业务错误。HTTP 层将其映射为
// {"error":{"code","message","details"}} 结构与稳定的状态码。
package apperr

import (
	"errors"
	"fmt"
	"net/http"
)

// 错误码常量，供客户端稳定判断。
const (
	CodeValidation      = "VALIDATION"               // 请求参数非法
	CodeNotFound        = "NOT_FOUND"                // 资源不存在
	CodeStateConflict   = "STATE_CONFLICT"           // 状态机不允许的转换
	CodeVersionConflict = "VERSION_CONFLICT"         // 乐观锁版本不匹配
	CodeRuleViolation   = "RULE_VIOLATION"           // 领域规则被拒绝
	CodeIdemConflict    = "IDEMPOTENCY_KEY_CONFLICT" // 幂等键被不同请求复用
	CodeInternal        = "INTERNAL"                 // 服务内部错误
)

// Error 为统一业务错误类型。
type Error struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
	Status  int            `json:"-"`
}

// Error 实现 error 接口。
func (e *Error) Error() string { return fmt.Sprintf("%s: %s", e.Code, e.Message) }

// With 附加错误细节并返回自身，便于链式调用。
func (e *Error) With(key string, value any) *Error {
	if e.Details == nil {
		e.Details = map[string]any{}
	}
	e.Details[key] = value
	return e
}

// Validation 构造参数校验错误。
func Validation(msg string) *Error {
	return &Error{Code: CodeValidation, Message: msg, Status: http.StatusBadRequest}
}

// Validationf 按格式构造参数校验错误。
func Validationf(format string, args ...any) *Error {
	return Validation(fmt.Sprintf(format, args...))
}

// NotFound 构造资源不存在错误。
func NotFound(msg string) *Error {
	return &Error{Code: CodeNotFound, Message: msg, Status: http.StatusNotFound}
}

// NotFoundf 按格式构造资源不存在错误。
func NotFoundf(format string, args ...any) *Error {
	return NotFound(fmt.Sprintf(format, args...))
}

// StateConflict 构造状态机冲突错误。
func StateConflict(msg string) *Error {
	return &Error{Code: CodeStateConflict, Message: msg, Status: http.StatusConflict}
}

// StateConflictf 按格式构造状态机冲突错误。
func StateConflictf(format string, args ...any) *Error {
	return StateConflict(fmt.Sprintf(format, args...))
}

// VersionConflict 构造乐观锁冲突错误。
func VersionConflict(entity, id string) *Error {
	return &Error{
		Code:    CodeVersionConflict,
		Message: fmt.Sprintf("%s %s 版本不匹配，请刷新后重试", entity, id),
		Status:  http.StatusConflict,
	}
}

// RuleViolation 构造领域规则拒绝错误。
func RuleViolation(msg string) *Error {
	return &Error{Code: CodeRuleViolation, Message: msg, Status: http.StatusUnprocessableEntity}
}

// RuleViolationf 按格式构造领域规则拒绝错误。
func RuleViolationf(format string, args ...any) *Error {
	return RuleViolation(fmt.Sprintf(format, args...))
}

// IdemConflict 构造幂等键冲突错误。
func IdemConflict(key string) *Error {
	return &Error{
		Code:    CodeIdemConflict,
		Message: fmt.Sprintf("幂等键 %s 已被不同请求使用", key),
		Status:  http.StatusConflict,
	}
}

// Internal 构造内部错误并包装原始错误。
func Internal(err error) *Error {
	e := &Error{Code: CodeInternal, Message: "服务内部错误", Status: http.StatusInternalServerError}
	return e.With("cause", err.Error())
}

// As 为 errors.As 的便捷包装。
func As(err error) (*Error, bool) {
	var ae *Error
	if errors.As(err, &ae) {
		return ae, true
	}
	return nil, false
}
