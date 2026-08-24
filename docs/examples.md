# 接口调用示例

以下示例假设服务运行于 `http://localhost:8080`，演示完整业务链。
所有写接口均可加 `-H 'Idempotency-Key: <唯一键>'` 获得幂等保护。

## 1. 线路建档与支架拓扑

```bash
# 建档
curl -s -X POST localhost:8080/api/v1/lines \
  -H 'Content-Type: application/json' -H 'X-Actor: 调度员甲' \
  -d '{"code":"RW-001","name":"雪峰一号索道","region":"北岭山区"}'
# => 记下 id，例如 ln_20260824080000.000000000-ab12cd34ef56

# 激活（草稿 -> 运营中），携带当前 version
curl -s -X PATCH localhost:8080/api/v1/lines/ln_xxx \
  -d '{"status":"active","version":1}'

# 支架区段（两个）
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/sections \
  -d '{"seq":1,"tower_from":"T1","tower_to":"T2","length_m":820,"base_risk":2}'
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/sections \
  -d '{"seq":2,"tower_from":"T2","tower_to":"T3","length_m":640,"base_risk":4}'

# 驱动站与迂回站
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/stations -d '{"kind":"drive","name":"下站驱动"}'
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/stations -d '{"kind":"return","name":"上站迂回"}'
```

## 2. 气象规则启用与风速积雪采集

```bash
# 创建规则版本
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/rules -d '{
  "wind_warn_ms":12,"wind_stop_ms":17,
  "visibility_warn_m":800,"visibility_stop_m":300,
  "snowfall_warn_cm":10,"snowfall_stop_cm":25,"max_load_pct":100}'

# 启用（携带 version）
curl -s -X POST localhost:8080/api/v1/rules/rule_xxx/enable -d '{"version":1}'

# 上报观测（每 10 分钟内至少一条，保证窗口连续性）
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/observations -d '{
  "observed_at":"2026-08-24T08:00:00Z","wind_ms":5.2,"visibility_m":2000,"snowfall_cm":2,"temp_c":-3}'
```

## 3. 运营计划与开窗

```bash
# 制定运营计划（冻结快照，响应内含 snapshot）
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/windows -d '{
  "planned_start":"2026-08-24T09:00:00Z","planned_end":"2026-08-24T17:00:00Z"}'

# 开窗
curl -s -X POST localhost:8080/api/v1/windows/win_xxx/open -d '{"version":1}'
```

## 4. 天气预警与停运封锁

```bash
# 停运命令（幂等键），同事务建立封锁、异常关闭运营中窗口并启用隔离工单
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/shutdown-commands \
  -H 'Idempotency-Key: storm-20260824-01' \
  -d '{"idempotency_key":"storm-20260824-01","reason":"阵风 21m/s 超过停运阈值"}'
# 重复提交同一 idempotency_key 返回首次结果（replayed=true）
```

## 5. 检修隔离与分区巡检（关联复检）

```bash
# 完成隔离工单
curl -s -X POST localhost:8080/api/v1/work-orders/wo_xxx/finish -d '{"version":1}'

# 解除封锁
curl -s -X POST localhost:8080/api/v1/lockouts/lck_xxx/release

# 异常关闭后只能建立关联复检轮次（例行轮次将被拒绝，返回 RULE_VIOLATION）
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/inspection-rounds \
  -d '{"kind":"recheck","linked_round_id":""}'

# 录入分区巡检记录（每个区段一条）
curl -s -X POST localhost:8080/api/v1/rounds/rnd_xxx/entries \
  -d '{"section_id":"sec_1","result":"pass"}'
curl -s -X POST localhost:8080/api/v1/rounds/rnd_xxx/entries \
  -d '{"section_id":"sec_2","result":"anomaly","note":"钢丝绳断丝"}'

# 封存（事务：封存 + 异常生成；高危异常自动生成处置工单）
curl -s -X POST localhost:8080/api/v1/rounds/rnd_xxx/seal -d '{"version":1}'
```

## 6. 载荷试验与救援确认

```bash
# 载荷试验通过（事务：试验 + 生成待复核许可）
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/load-tests \
  -d '{"load_pct":100,"result":"pass"}'

# 救援预案：创建 -> 生效 -> 资源确认
curl -s -X POST localhost:8080/api/v1/lines/ln_xxx/rescue-plans \
  -d '{"name":"雪崩救援预案","resources":["救援一队","直升机","医疗组"]}'
curl -s -X POST localhost:8080/api/v1/rescue-plans/plan_xxx/activate -d '{"version":1}'
curl -s -X POST localhost:8080/api/v1/rescue-plans/plan_xxx/confirmations \
  -d '{"confirmed_by":"救援队长","note":"全部资源就位"}'
```

## 7. 复开复核与许可签发

```bash
# 复核：重估六项条件并固化快照（响应含 conditions.gaps 中文缺口）
curl -s -X POST localhost:8080/api/v1/permits/pmt_xxx/review -d '{"version":1}'

# 签发（条件全满足，返回 issued_at 与 expires_at）
curl -s -X POST localhost:8080/api/v1/permits/pmt_xxx/issue -d '{"version":2}'
```

## 8. 分析查询

```bash
# 风雪连续恶化线路
curl -s 'localhost:8080/api/v1/queries/worsening-lines?hours=3&min_points=3'

# 支架风险排序
curl -s 'localhost:8080/api/v1/queries/section-risk?line_id=ln_xxx'

# 检修资源冲突
curl -s 'localhost:8080/api/v1/queries/crew-conflicts'

# 复开条件缺口
curl -s 'localhost:8080/api/v1/queries/reopen-gaps'

# 稳定分页
curl -s 'localhost:8080/api/v1/lines?limit=10'
curl -s 'localhost:8080/api/v1/lines?limit=10&cursor=<next_cursor>'

# 审计与后台作业
curl -s 'localhost:8080/api/v1/audit?entity=permit'
curl -s 'localhost:8080/api/v1/jobs?status=failed'
curl -s -X POST localhost:8080/api/v1/jobs/job_xxx/retry
```
