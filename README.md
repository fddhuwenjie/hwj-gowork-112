# 高山索道风雪监测、检修封锁与运营复开服务

单进程 Go HTTP JSON 服务，基于 `database/sql` 与真实嵌入式 SQLite（WAL 模式）
持久化到 `DB_PATH`，覆盖索道线路建档、支架拓扑、风雪规则、气象采集、运营窗口、
停运封锁、检修隔离、分区巡检、载荷试验、救援确认与复开许可签发的完整业务闭环。

## 特性

- **窗口快照冻结**：运行窗口创建时冻结线路区段、风雪等级、载荷规则与设备状态；
- **气象连续性**：风速与能见度数据必须在整个窗口内连续有效（边界恰好等于
  最大间隔视为有效），失败即异常关闭并要求关联复检；
- **真实事务**：停运封锁与工单启用、巡检封存与异常生成、载荷试验与复开许可
  均在同一 SQLite 事务内完成，失败整体回滚；
- **幂等与乐观锁**：停运命令幂等键去重，全部 POST 支持 `Idempotency-Key`，
  状态变更必须携带 `version`；
- **后台作业**：极端天气扫描、检修超时、运营窗口临期、许可到期与失败作业重试，
  执行记录持久化，支持崩溃后重启恢复；
- **分析查询**：风雪连续恶化线路、支架风险排序、检修资源冲突、复开条件缺口；
- **工程能力**：`/healthz`、统一错误结构、结构化 JSON 日志、优雅关闭、可注入时钟。

## 快速开始

```bash
go build ./cmd/server
PORT=8080 DB_PATH=data/sudao.db ./server
curl -s localhost:8080/healthz
```

运行测试（全部使用真实临时 SQLite 文件与可注入手动时钟）：

```bash
go test ./...
go vet ./...
```

## 文档

| 文档 | 内容 |
| --- | --- |
| [docs/domain.md](docs/domain.md) | 中文领域说明与关键业务规则 |
| [docs/state-machine.md](docs/state-machine.md) | 状态转换表 |
| [docs/data-model.md](docs/data-model.md) | 数据模型（SQLite schema） |
| [docs/api.md](docs/api.md) | HTTP JSON 接口契约 |
| [docs/deployment.md](docs/deployment.md) | 部署、环境变量与后台作业 |
| [docs/examples.md](docs/examples.md) | 端到端 curl 示例 |

## 架构分层

```
cmd/server            入口：装配、信号处理、优雅关闭
internal/config       环境变量配置
internal/clock        可注入时钟（真实/手动）
internal/apperr       统一业务错误
internal/logx         结构化 JSON 日志
internal/httpx        路由、响应、中间件、分页、幂等键
internal/httpapi      HTTP 处理器（薄层）
internal/domain       实体、状态机、风雪规则、连续性、复开条件、快照
internal/service      业务用例与事务编排
internal/repo         SQLite 仓储（Querier 抽象，同事务复用）
internal/store/sqlite 连接、迁移、事务辅助
internal/audit        审计留痕（与业务同事务）
internal/jobs         后台作业调度器与五个周期作业
internal/testutil     测试装配（真实临时 SQLite + 手动时钟）
```

## Docker

```bash
./build_docker.sh hwj-gowork-112:amd64 linux/amd64
./build_docker.sh hwj-gowork-112:arm64 linux/arm64
```

基础镜像固定 `golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd`，
Go toolchain go1.26.5、go.mod 语言版本 go 1.21、GOTOOLCHAIN=local，
支持 linux/amd64 与 linux/arm64 双架构构建及无网络运行验收，
详见 [BENZHI_README.md](BENZHI_README.md) 与 [docs/deployment.md](docs/deployment.md)。
