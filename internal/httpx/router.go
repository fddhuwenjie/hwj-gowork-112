// Package httpx 提供 HTTP 基础设施：轻量路由（go1.21 兼容的路径参数）、
// 统一 JSON 响应、错误映射、请求日志、panic 恢复、幂等键与稳定分页解析。
package httpx

import (
	"context"
	"net/http"
	"strings"
)

// Handler 为返回错误的业务处理器，错误由路由统一映射为 JSON 响应。
type Handler func(w http.ResponseWriter, r *http.Request) error

// Middleware 为 HTTP 中间件。
type Middleware func(Handler) Handler

type paramKey struct{}

type segment struct {
	literal string
	param   string
}

type route struct {
	method   string
	segments []segment
	handler  Handler
}

// Router 为支持 /api/v1/lines/{id} 形式路径参数的轻量路由器。
// go.mod 语言版本为 1.21，标准库 ServeMux 不提供方法感知与通配符，故自行实现。
type Router struct {
	routes      []route
	middlewares []Middleware
}

// NewRouter 创建路由器。
func NewRouter(middlewares ...Middleware) *Router {
	return &Router{middlewares: middlewares}
}

// Handle 注册路由，pattern 形如 "POST /api/v1/lines/{id}/sections"。
func (rt *Router) Handle(method, pattern string, h Handler) {
	segs := []segment{}
	for _, part := range strings.Split(strings.Trim(pattern, "/"), "/") {
		if part == "" {
			continue
		}
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			segs = append(segs, segment{param: part[1 : len(part)-1]})
			continue
		}
		segs = append(segs, segment{literal: part})
	}
	rt.routes = append(rt.routes, route{method: method, segments: segs, handler: h})
}

// GET 注册 GET 路由。
func (rt *Router) GET(pattern string, h Handler) { rt.Handle(http.MethodGet, pattern, h) }

// POST 注册 POST 路由。
func (rt *Router) POST(pattern string, h Handler) { rt.Handle(http.MethodPost, pattern, h) }

// PATCH 注册 PATCH 路由。
func (rt *Router) PATCH(pattern string, h Handler) { rt.Handle(http.MethodPatch, pattern, h) }

// ServeHTTP 实现 http.Handler。
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	pathSegs := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	pathMatched := false
	for _, ro := range rt.routes {
		if len(ro.segments) != len(pathSegs) {
			continue
		}
		params := map[string]string{}
		matched := true
		for i, seg := range ro.segments {
			if seg.param != "" {
				params[seg.param] = pathSegs[i]
				continue
			}
			if seg.literal != pathSegs[i] {
				matched = false
				break
			}
		}
		if !matched {
			continue
		}
		if ro.method != r.Method {
			pathMatched = true
			continue
		}
		h := ro.handler
		for i := len(rt.middlewares) - 1; i >= 0; i-- {
			h = rt.middlewares[i](h)
		}
		ctx := context.WithValue(r.Context(), paramKey{}, params)
		if err := h(w, r.WithContext(ctx)); err != nil {
			WriteError(w, err)
		}
		return
	}
	if pathMatched {
		WriteError(w, errMethodNotAllowed(r.Method, r.URL.Path))
		return
	}
	WriteError(w, errNotFoundRoute(r.URL.Path))
}

// Param 读取路径参数。
func Param(r *http.Request, name string) string {
	if params, ok := r.Context().Value(paramKey{}).(map[string]string); ok {
		return params[name]
	}
	return ""
}
