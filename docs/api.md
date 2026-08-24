# 接口契约

全部接口为 HTTP JSON，前缀 `/api/v1`。时间使用 RFC3339（UTC）。
操作者可经 `X-Actor` 请求头传入（审计使用），请求可携带 `X-Request-Id`。

## 通用约定

### 统一错误

```json
{ "error": { "code": "VALIDATION", "message": "线路代码、名称与所在山区均不能为空", "details": {} } }
```

| 错误码 | HTTP | 含义 |
| --- | --- | --- |
| VALIDATION | 400 | 请求参数非法 |
| NOT_FOUND | 404 | 资源不存在 |
| STATE_CONFLICT | 409 | 状态机不允许的转换 / 唯一约束冲突 |
| VERSION_CONFLICT | 409 | 乐观锁版本不匹配 |
| IDEMPOTENCY_KEY_CONFLICT | 409 | 幂等键被不同请求体复用 |
| RULE_VIOLATION | 422 | 领域规则被拒绝（携带 details.gaps 等细节） |
| INTERNAL | 500 | 服务内部错误 |

### 稳定分页

列表接口统一：`GET ...?cursor=<上一页 next_cursor>&limit=<1..100，默认 20>`，
响应 `{ "items": [...], "next_cursor": "..." }`（`next_cursor` 为空表示最后一页）。

### 幂等键

全部 POST 接口支持 `Idempotency-Key` 请求头：相同 endpoint+key 且请求体一致时
原样重放首次响应（响应头 `X-Idempotent-Replay: true`）；请求体不同返回 409。
停运命令额外要求请求体携带 `idempotency_key` 字段（全局唯一）。

### 乐观锁

状态变更（PATCH 及 open/close/seal/enable/issue 等动作）必须在请求体携带当前
`version`；不匹配返回 `VERSION_CONFLICT`。

## 端点一览

### 健康检查
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | /healthz | 健康检查（含数据库连通性） |

### 线路 / 区段 / 站点
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | /api/v1/lines | 线路建档 `{code,name,region}` |
| GET | /api/v1/lines | 分页列表，`status` 可选过滤 |
| GET | /api/v1/lines/{id} | 详情 |
| PATCH | /api/v1/lines/{id} | 状态变更 `{status,version}` |
| POST | /api/v1/lines/{id}/sections | 追加区段 `{seq,tower_from,tower_to,length_m,base_risk}` |
| GET | /api/v1/lines/{id}/sections | 分页列表 |
| PATCH | /api/v1/sections/{id} | 修改 `{base_risk?,status?,version}` |
| POST | /api/v1/lines/{id}/stations | 登记站点 `{kind:drive/return,name}` |
| GET | /api/v1/lines/{id}/stations | 分页列表 |
| PATCH | /api/v1/stations/{id} | 设备状态 `{device_status,version}` |

### 风雪规则 / 气象观测
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | /api/v1/lines/{id}/rules | 创建规则版本（阈值 + max_load_pct） |
| GET | /api/v1/lines/{id}/rules | 分页列表 |
| POST | /api/v1/rules/{id}/enable | 启用 `{version}`（事务内停用其它版本） |
| POST | /api/v1/lines/{id}/observations | 上报观测 `{observed_at,wind_ms,visibility_m,snowfall_cm,temp_c}`，响应含 `late` |
| GET | /api/v1/lines/{id}/observations | 分页列表 |

### 运行窗口
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | /api/v1/lines/{id}/windows | 运营计划 `{planned_start,planned_end}`，冻结快照 |
| GET | /api/v1/lines/{id}/windows | 分页列表，`status` 可选过滤 |
| GET | /api/v1/windows/{id} | 详情（含冻结快照 snapshot） |
| POST | /api/v1/windows/{id}/open | 开窗 `{version}` |
| POST | /api/v1/windows/{id}/close | 关窗 `{version,reason?}`（连续性决定 closed/abnormal_closed） |

### 停运命令 / 封锁
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | /api/v1/lines/{id}/shutdown-commands | 下达命令 `{idempotency_key,reason}`（事务：命令+封锁+异常关窗+隔离工单） |
| GET | /api/v1/lines/{id}/shutdown-commands | 分页列表 |
| GET | /api/v1/lines/{id}/lockouts | 分页列表 |
| POST | /api/v1/lockouts/{id}/release | 解除封锁；重复解除返回 `STATE_CONFLICT`（409）并在 details 回传原 `released_at` |

### 检修工单 / 巡检 / 载荷试验 / 救援
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | /api/v1/lines/{id}/work-orders | 创建工单 `{title,section_ids,crew,deadline_at}`（校验窗口冲突） |
| GET | /api/v1/lines/{id}/work-orders | 分页列表 |
| GET | /api/v1/work-orders/{id} | 详情 |
| POST | /api/v1/work-orders/{id}/start | 开工 `{version}` |
| POST | /api/v1/work-orders/{id}/finish | 完工 `{version}` |
| POST | /api/v1/lines/{id}/inspection-rounds | 建立轮次 `{kind:routine/recheck,linked_round_id?}` |
| GET | /api/v1/lines/{id}/inspection-rounds | 分页列表 |
| GET | /api/v1/rounds/{id} | 轮次 + 全部巡检记录 |
| POST | /api/v1/rounds/{id}/entries | 录入记录 `{section_id,result:pass/anomaly,note?}` |
| POST | /api/v1/rounds/{id}/seal | 封存 `{version}`（事务：封存+异常生成，缺覆盖整体回滚） |
| POST | /api/v1/lines/{id}/load-tests | 登记试验 `{work_order_id?,load_pct,result,tested_at?}`（事务：试验+许可生成） |
| GET | /api/v1/lines/{id}/load-tests | 分页列表 |
| POST | /api/v1/lines/{id}/rescue-plans | 创建预案 `{name,resources[]}` |
| GET | /api/v1/lines/{id}/rescue-plans | 分页列表 |
| POST | /api/v1/rescue-plans/{id}/activate | 生效 `{version}` |
| POST | /api/v1/rescue-plans/{id}/confirmations | 资源确认 `{confirmed_by,note?}` |
| GET | /api/v1/lines/{id}/rescue-confirmations | 分页列表 |

### 复开许可
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | /api/v1/lines/{id}/permits | 分页列表，`status` 可选过滤 |
| GET | /api/v1/permits/{id} | 详情（含条件快照 conditions 与缺口 gaps） |
| POST | /api/v1/permits/{id}/review | 复开复核 `{version}`（重估并固化快照） |
| POST | /api/v1/permits/{id}/issue | 签发 `{version}`（六项条件全满足，带有效期） |
| POST | /api/v1/permits/{id}/reject | 驳回 `{version,reason?}` |

### 分析查询 / 预警 / 审计 / 作业
| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | /api/v1/queries/worsening-lines?hours=3&min_points=3 | 风雪连续恶化线路 |
| GET | /api/v1/queries/section-risk?line_id=... | 支架风险排序（基础风险*10+异常*20+活动工单*5） |
| GET | /api/v1/queries/crew-conflicts | 检修班组资源冲突（同班组时间重叠工单对） |
| GET | /api/v1/queries/reopen-gaps?line_id=... | 复开条件缺口（含中文 gaps） |
| GET | /api/v1/lines/{id}/alerts | 预警分页列表 |
| GET | /api/v1/audit?entity=&entity_id= | 审计分页查询 |
| GET | /api/v1/jobs?status= | 作业记录分页列表 |
| POST | /api/v1/jobs/{id}/retry | 手工重试失败作业 |
