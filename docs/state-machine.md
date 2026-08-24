# 状态转换表

本表与 `internal/domain/states.go` 中的状态机实现一一对应，是所有状态变更的唯一权威来源。
非法转换返回 `STATE_CONFLICT`（HTTP 409）。

## 索道线路 Line

| 当前状态 | 允许目标状态 | 说明 |
| --- | --- | --- |
| draft（草稿） | active | 建档完成后投入运营 |
| active（运营中） | suspended | 暂停运营 |
| suspended（已暂停） | active | 恢复运营 |
| active / suspended / draft | — | 其余转换一律拒绝 |

## 风雪规则版本 RuleVersion

| 当前状态 | 允许目标状态 | 说明 |
| --- | --- | --- |
| draft（草稿） | enabled | 启用（同事务停用同线路其它版本） |
| enabled（已启用） | disabled | 被新版本启用时自动停用 |
| disabled（已停用） | — | 终态，不可重新启用 |

## 运行窗口 Window

| 当前状态 | 允许目标状态 | 说明 |
| --- | --- | --- |
| planned（已计划） | open | 开窗运营（需通过封锁/工单/快照设备/气象锚点/复开许可校验） |
| planned | cancelled | 逾期未开窗由窗口临期作业自动取消 |
| open（运营中） | closed | 气象连续性校验通过，正常关闭 |
| open | abnormal_closed | 连续性校验失败或停运命令触发，异常关闭并标记必须复检 |
| closed / abnormal_closed / cancelled | — | 终态 |

## 检修工单 WorkOrder

| 当前状态 | 允许目标状态 | 说明 |
| --- | --- | --- |
| isolated（已隔离） | in_progress / done / timeout / cancelled | 开工、直接完工、超时、取消 |
| in_progress（检修中） | done / timeout | 完工或超期 |
| done / timeout / cancelled | — | 终态；timeout 仍阻断复开条件 |

## 巡检轮次 InspectionRound

| 当前状态 | 允许目标状态 | 说明 |
| --- | --- | --- |
| open（采集中） | sealed | 分区覆盖完整后封存（同事务生成异常） |
| sealed（已封存） | — | 终态，不可再录入或修改 |

## 复开许可 Permit

| 当前状态 | 允许目标状态 | 说明 |
| --- | --- | --- |
| pending（待复核） | issued / rejected / expired | 签发（需六项条件全满足）、驳回或过期 |
| issued（已签发） | expired | 超过有效期由许可到期作业置为到期 |
| expired / rejected | — | 终态 |

## 巡检结论与试验结论（枚举，无状态机）

- 巡检记录结论：`pass` / `anomaly`
- 载荷试验结论：`pass` / `fail`
- 设备状态：`normal` / `fault` / `maintenance`
- 区段状态：`normal` / `isolated` / `decommission`
- 预案状态：`draft` / `active`（同线路至多一个 active，生效时同事务停用其它预案）
- 作业记录状态：`pending` → `running` → `done` / `failed`（failed 按退避重试；重启时 running 恢复为 pending）
