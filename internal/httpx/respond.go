package httpx

import (
	"encoding/json"
	"errors"
	"net/http"

	"sudao/internal/apperr"
)

// errorBody 为统一错误响应结构。
type errorBody struct {
	Error *apperr.Error `json:"error"`
}

// JSON 以给定状态码输出 JSON 响应。
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if v == nil {
		return
	}
	_ = json.NewEncoder(w).Encode(v)
}

// Created 输出 201 创建成功响应。
func Created(w http.ResponseWriter, v any) { JSON(w, http.StatusCreated, v) }

// OK 输出 200 成功响应。
func OK(w http.ResponseWriter, v any) { JSON(w, http.StatusOK, v) }

// WriteError 将错误映射为统一 JSON 错误响应。
// 业务错误按 apperr.Error 携带的状态码输出，未知错误输出 500。
func WriteError(w http.ResponseWriter, err error) {
	if ae, ok := apperr.As(err); ok {
		JSON(w, ae.Status, errorBody{Error: ae})
		return
	}
	ae := apperr.Internal(err)
	JSON(w, ae.Status, errorBody{Error: ae})
}

// errNotFoundRoute 为路由不存在的错误。
func errNotFoundRoute(path string) *apperr.Error {
	return apperr.NotFound("接口不存在: " + path)
}

// errMethodNotAllowed 为方法不允许的错误。
func errMethodNotAllowed(method, path string) *apperr.Error {
	return &apperr.Error{
		Code:    "METHOD_NOT_ALLOWED",
		Message: "方法 " + method + " 不允许用于 " + path,
		Status:  http.StatusMethodNotAllowed,
	}
}

// Is 判断错误是否为给定码的业务错误（测试与中间件使用）。
func Is(err error, code string) bool {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code == code
	}
	return false
}
