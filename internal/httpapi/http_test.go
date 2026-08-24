package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"sudao/internal/apperr"
	"sudao/internal/httpapi"
	"sudao/internal/jobs"
	"sudao/internal/logx"
	"sudao/internal/testutil"
)

// newHTTPServer 基于测试环境装配真实 HTTP 服务器（httptest）。
func newHTTPServer(t *testing.T, env *testutil.Env) *httptest.Server {
	t.Helper()
	sched := jobs.NewSchedulerWithWorkers(env.Deps.DB, env.Clock, env.Deps.Cfg,
		logx.NewTo(io.Discard, 0), env.Svc, env.Deps)
	srv := httptest.NewServer(httpapi.NewServer(env.Svc, env.Deps, sched, logx.NewTo(io.Discard, 0)).Router())
	t.Cleanup(srv.Close)
	return srv
}

// doJSON 发起 JSON 请求并解析响应。
func doJSON(t *testing.T, method, url string, body any, headers map[string]string) (int, map[string]any, http.Header) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("序列化请求体失败: %v", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("构造请求失败: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	parsed := map[string]any{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &parsed); err != nil {
			t.Fatalf("响应不是合法 JSON: %s", raw)
		}
	}
	return resp.StatusCode, parsed, resp.Header
}

// TestHealthz 健康检查端点。
func TestHealthz(t *testing.T) {
	env := testutil.NewEnv(t)
	srv := newHTTPServer(t, env)
	status, body, _ := doJSON(t, http.MethodGet, srv.URL+"/healthz", nil, nil)
	if status != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("健康检查应返回 ok，实际 %d %v", status, body)
	}
}

// TestUnifiedErrorShape 统一错误结构：{"error":{"code","message"}}。
func TestUnifiedErrorShape(t *testing.T) {
	env := testutil.NewEnv(t)
	srv := newHTTPServer(t, env)
	// 不存在的线路 → NOT_FOUND。
	status, body, _ := doJSON(t, http.MethodGet, srv.URL+"/api/v1/lines/ln_不存在", nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("应返回 404，实际 %d", status)
	}
	errObj, ok := body["error"].(map[string]any)
	if !ok || errObj["code"] != "NOT_FOUND" || errObj["message"] == "" {
		t.Fatalf("统一错误结构不符: %v", body)
	}
	// 非法 JSON → VALIDATION。
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/v1/lines", strings.NewReader("{bad"))
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("请求失败: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应返回 400，实际 %d", resp.StatusCode)
	}
}

// TestHTTPEndToEnd HTTP 端到端：建档 → 拓扑 → 规则 → 观测 → 计划 → 开窗。
func TestHTTPEndToEnd(t *testing.T) {
	env := testutil.NewEnv(t)
	srv := newHTTPServer(t, env)
	base := srv.URL + "/api/v1"

	status, line, _ := doJSON(t, http.MethodPost, base+"/lines", map[string]any{
		"code": "RW-H1", "name": "端到端索道", "region": "测试山区",
	}, map[string]string{"X-Actor": "e2e"})
	if status != http.StatusCreated {
		t.Fatalf("建档应返回 201，实际 %d %v", status, line)
	}
	lineID := line["id"].(string)
	if _, body, _ := doJSON(t, http.MethodPatch, base+"/lines/"+lineID, map[string]any{
		"status": "active", "version": 1,
	}, nil); body["status"] != "active" {
		t.Fatalf("激活线路失败: %v", body)
	}
	var sectionID string
	for i := 1; i <= 2; i++ {
		_, sec, _ := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/sections", map[string]any{
			"seq": i, "tower_from": "TA", "tower_to": "TB", "length_m": 600, "base_risk": 2,
		}, nil)
		sectionID = sec["id"].(string)
	}
	_ = sectionID
	doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/stations", map[string]any{
		"kind": "drive", "name": "驱动站",
	}, nil)
	_, rule, _ := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/rules", map[string]any{
		"wind_warn_ms": 12, "wind_stop_ms": 17,
		"visibility_warn_m": 800, "visibility_stop_m": 300,
		"snowfall_warn_cm": 10, "snowfall_stop_cm": 25, "max_load_pct": 100,
	}, nil)
	ruleID := rule["id"].(string)
	if _, body, _ := doJSON(t, http.MethodPost, base+"/rules/"+ruleID+"/enable", map[string]any{
		"version": 1,
	}, nil); body["status"] != "enabled" {
		t.Fatalf("启用规则失败: %v", body)
	}
	doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/observations", map[string]any{
		"observed_at": env.Clock.Now(), "wind_ms": 5, "visibility_m": 2000, "snowfall_cm": 2, "temp_c": -3,
	}, nil)
	_, win, _ := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/windows", map[string]any{
		"planned_start": env.Clock.Now(), "planned_end": env.Clock.Now().Add(2 * 3600 * 1e9),
	}, nil)
	winID := win["id"].(string)
	snap := win["snapshot"].(map[string]any)
	if snap["rule"].(map[string]any)["id"] != ruleID {
		t.Fatalf("窗口快照应冻结启用规则")
	}
	status, opened, _ := doJSON(t, http.MethodPost, base+"/windows/"+winID+"/open", map[string]any{
		"version": 1,
	}, nil)
	if status != http.StatusOK || opened["status"] != "open" {
		t.Fatalf("开窗失败: %d %v", status, opened)
	}
}

// TestHTTPIdempotencyKey 通用幂等键：相同键重放首次响应，不同请求体冲突。
func TestHTTPIdempotencyKey(t *testing.T) {
	env := testutil.NewEnv(t)
	srv := newHTTPServer(t, env)
	base := srv.URL + "/api/v1"
	_, line, _ := doJSON(t, http.MethodPost, base+"/lines", map[string]any{
		"code": "RW-H2", "name": "幂等索道", "region": "测试山区",
	}, nil)
	lineID := line["id"].(string)

	payload := map[string]any{"idempotency_key": "cmd-key-1", "reason": "大风"}
	headers := map[string]string{"Idempotency-Key": "cmd-key-1"}
	status1, body1, _ := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/shutdown-commands", payload, headers)
	if status1 != http.StatusCreated {
		t.Fatalf("首次命令应返回 201，实际 %d %v", status1, body1)
	}
	status2, body2, header2 := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/shutdown-commands", payload, headers)
	if status2 != http.StatusCreated || header2.Get("X-Idempotent-Replay") != "true" {
		t.Fatalf("重复命令应原样重放并标记，实际 %d", status2)
	}
	cmd1 := body1["command"].(map[string]any)["id"]
	cmd2 := body2["command"].(map[string]any)["id"]
	if cmd1 != cmd2 {
		t.Fatalf("重放应返回同一命令")
	}
	// 相同键不同请求体 → 409 冲突。
	status3, body3, _ := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/shutdown-commands",
		map[string]any{"idempotency_key": "cmd-key-1", "reason": "暴雪"}, headers)
	if status3 != http.StatusConflict {
		t.Fatalf("不同请求体复用幂等键应返回 409，实际 %d %v", status3, body3)
	}
}

// TestHTTPLockoutReleaseRepeatConflict 校验解除封锁的重复请求返回状态冲突，
// 并在错误细节中回传原有解除时刻，避免值班人员误以为重复操作仍然有效。
// 复现现场问题：索道停运后解除封锁时网络重试让同一解除请求再次到达，
// 旧实现把已解除的封锁当成成功再次返回 200。
func TestHTTPLockoutReleaseRepeatConflict(t *testing.T) {
	env := testutil.NewEnv(t)
	srv := newHTTPServer(t, env)
	base := srv.URL + "/api/v1"
	_, line, _ := doJSON(t, http.MethodPost, base+"/lines", map[string]any{
		"code": "RW-RL2", "name": "重试索道", "region": "测试山区",
	}, map[string]string{"X-Actor": "dispatcher"})
	lineID := line["id"].(string)

	// 下达停运命令建立封锁。
	_, issue, _ := doJSON(t, http.MethodPost, base+"/lines/"+lineID+"/shutdown-commands",
		map[string]any{"idempotency_key": "cmd-rel", "reason": "大风"}, nil)
	lockoutID := issue["lockout"].(map[string]any)["id"].(string)

	// 首次解除成功。
	status, body, _ := doJSON(t, http.MethodPost, base+"/lockouts/"+lockoutID+"/release", nil,
		map[string]string{"X-Actor": "dispatcher"})
	if status != http.StatusOK {
		t.Fatalf("首次解除应返回 200，实际 %d %v", status, body)
	}
	releasedAt := body["released_at"]
	if releasedAt == nil || releasedAt == "" {
		t.Fatalf("首次解除应回传解除时刻，实际 %v", releasedAt)
	}

	// 网络重试：同一解除请求再次到达，应返回 409 状态冲突，而非再次 200。
	status2, body2, _ := doJSON(t, http.MethodPost, base+"/lockouts/"+lockoutID+"/release", nil,
		map[string]string{"X-Actor": "dispatcher"})
	if status2 != http.StatusConflict {
		t.Fatalf("重复解除应返回 409 状态冲突，实际 %d %v", status2, body2)
	}
	errObj, ok := body2["error"].(map[string]any)
	if !ok || errObj["code"] != apperr.CodeStateConflict || errObj["message"] == "" {
		t.Fatalf("重复解除应回传 STATE_CONFLICT 错误，实际 %v", body2)
	}
	// 错误细节应回传原有解除时刻，便于值班人员核对。
	if errObj["details"] == nil {
		t.Fatalf("错误应携带 details 供核对，实际 %v", body2)
	}
	details := errObj["details"].(map[string]any)
	if details["lockout_id"] != lockoutID {
		t.Fatalf("错误细节应回传封锁 id，实际 %v", details)
	}
	if details["released_at"] != releasedAt {
		t.Fatalf("错误细节应回传原有解除时刻 %v，实际 %v", releasedAt, details["released_at"])
	}
}
