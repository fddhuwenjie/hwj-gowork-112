# 数据模型

持久化采用真实嵌入式 SQLite（`database/sql` + `modernc.org/sqlite`，WAL 模式），
文件路径由 `DB_PATH` 指定，禁止使用 `:memory:`。时间统一为 UTC、RFC3339Nano 文本；
布尔以 INTEGER 0/1 存储；快照与条件以 JSON 文本存储。schema 版本由
`PRAGMA user_version` 管理，迁移脚本幂等。

## 表结构

### lines 索道线路
| 列 | 类型 | 说明 |
| --- | --- | --- |
| id | TEXT PK | 可排序主键（`ln_时间戳-随机`） |
| code | TEXT UNIQUE | 线路代码 |
| name / region | TEXT | 名称 / 所在山区 |
| status | TEXT | draft / active / suspended |
| recheck_required | INTEGER | 1 = 异常关闭未消解，只允许关联复检 |
| version | INTEGER | 乐观锁版本 |
| created_at / updated_at | TEXT | 创建 / 更新时间 |

### sections 支架区段
| 列 | 类型 | 说明 |
| --- | --- | --- |
| id | TEXT PK | 主键 |
| line_id | TEXT FK→lines | 所属线路 |
| seq | INTEGER | 区段序号，UNIQUE(line_id, seq) |
| tower_from / tower_to | TEXT | 起止支架 |
| length_m | REAL | 长度（米） |
| base_risk | INTEGER | 基础风险 1..5 |
| status | TEXT | normal / isolated / decommission |
| version / created_at / updated_at | — | 乐观锁与时间戳 |

### stations 驱动站
id PK、line_id FK、kind（drive/return）、name、device_status（normal/fault/maintenance）、version、时间戳。

### rule_versions 风雪规则版本
id PK、line_id FK、version_no（UNIQUE(line_id, version_no)）、wind_warn_ms、wind_stop_ms、
visibility_warn_m、visibility_stop_m、snowfall_warn_cm、snowfall_stop_cm、max_load_pct、
status（draft/enabled/disabled）、enabled_at、version、时间戳。

### observations 气象观测
id PK、line_id FK、observed_at、received_at、wind_ms、visibility_m、snowfall_cm、temp_c、
late（迟到标记）、seq（线路内单调序号）、created_at。
索引：`(line_id, observed_at)`、`(line_id, id)`。

### windows 运行窗口
id PK、line_id FK、planned_start、planned_end、status（planned/open/closed/abnormal_closed/cancelled）、
snapshot（JSON：冻结的区段/规则/站点快照）、close_reason、opened_at、closed_at、version、时间戳。
索引：`(line_id, id)`、`(status, planned_end)`。

### shutdown_commands 停运命令
id PK、line_id FK、idempotency_key UNIQUE、reason、created_at。

### lockouts 停运封锁
id PK、line_id FK、command_id FK→shutdown_commands、active、released_at、created_at。
索引：`(line_id, active)`。

### work_orders 检修工单
id PK、line_id FK、lockout_id、title、section_ids（JSON 数组）、crew、status
（isolated/in_progress/done/timeout/cancelled）、deadline_at、started_at、finished_at、
version、时间戳。索引：`(line_id, id)`、`(status, deadline_at)`。

### inspection_rounds / inspection_entries / anomalies 巡检
- 轮次：id PK、line_id FK、kind（routine/recheck）、linked_round_id、status（open/sealed）、sealed_at、version、时间戳。
- 记录：id PK、round_id FK、section_id FK、result（pass/anomaly）、note、UNIQUE(round_id, section_id)。
- 异常：id PK、round_id FK、line_id、section_id FK、severity（medium/high）、work_order_id、created_at。

### load_tests 载荷试验
id PK、line_id FK、work_order_id、load_pct、result（pass/fail）、tested_at、created_at。

### rescue_plans / rescue_confirmations 救援
- 预案：id PK、line_id FK、name、resources（JSON 数组）、status（draft/active）、version、时间戳。
- 确认：id PK、plan_id FK、line_id、confirmed_by、note、created_at。

### permits 复开许可
id PK、line_id FK、load_test_id、round_id、confirmation_id、status
（pending/issued/expired/rejected）、conditions（JSON 条件快照，含 evaluated_at 与中文缺口 gaps）、
issued_at、expires_at、version、时间戳。索引：`(line_id, id)`、`(status, expires_at)`。

### alerts 预警
id PK、line_id、kind、level（warn/stop）、message、created_at。索引：`(line_id, kind, created_at)`。

### audit_events 审计
id PK、entity、entity_id、action、actor、payload（JSON）、created_at。
索引：`(entity, entity_id, id)`。

### job_runs 作业记录
id PK、kind、status（pending/running/done/failed）、attempts、max_attempts、last_error、
run_after（下次可执行时间）、created_at、updated_at。索引：`(status, run_after)`。

### idempotency_keys 幂等键
(endpoint, key) 联合主键、request_hash（请求体 SHA-256）、response、status_code、created_at。

## 可排序主键与稳定分页

主键格式为 `前缀_UTC时间戳(纳秒)-随机后缀`，字典序与创建时间序一致。
列表接口统一采用 `WHERE id > :cursor ORDER BY id LIMIT :limit+1` 的游标分页，
翻页期间插入的新记录只影响后续页，已翻过的页不回溯、不重漏。
