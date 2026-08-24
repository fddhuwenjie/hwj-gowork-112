# 部署说明

## 运行环境

- 单进程 Go HTTP JSON 服务，无外部服务依赖；
- 真实嵌入式 SQLite 持久化到 `DB_PATH`（WAL 模式），禁止使用 `:memory:`；
- Go toolchain `go1.26.5`，go.mod 语言版本 `go 1.21`，`GOTOOLCHAIN=local`。

## 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| PORT | 8080 | HTTP 监听端口 |
| DB_PATH | data/sudao.db | SQLite 数据库文件路径（必须指向真实文件） |
| OBS_MAX_GAP_MINUTES | 10 | 窗口内观测最大允许间隔（分钟） |
| OBS_LATE_AFTER_MINUTES | 30 | 观测迟到阈值（分钟） |
| PERMIT_TTL_HOURS | 24 | 复开许可有效期（小时） |
| JOB_INTERVAL_SECONDS | 5 | 后台作业调度周期（秒） |
| JOB_RETRY_BACKOFF_SECONDS | 30 | 失败作业基础重试退避（秒，按次数线性放大） |
| JOB_MAX_ATTEMPTS | 5 | 失败作业最大执行次数 |
| WINDOW_EXPIRE_LEAD_MINUTES | 30 | 运营窗口临期判定提前量（分钟） |
| ALERT_DEDUPE_MINUTES | 30 | 同类预警去重窗口（分钟） |
| SHUTDOWN_GRACE_SECONDS | 10 | 优雅关闭最长等待（秒） |

## 本地运行

```bash
go build ./cmd/server
PORT=8080 DB_PATH=data/sudao.db ./server
# 健康检查
curl -s http://localhost:8080/healthz
```

## Docker 构建（支持 linux/amd64、linux/arm64）

基础镜像固定为 `golang@sha256:53eeac89074db483fdf0ab3be1df32bf6e47562263d2d0d6baa7f26acb4957dd`。

```bash
# 标准 Dockerfile
./build_docker.sh hwj-gowork-112:amd64 linux/amd64
./build_docker.sh hwj-gowork-112:arm64 linux/arm64

# 评测用 benzhi.Dockerfile（与 Dockerfile 逐字一致）
./build_benzhi_docker.sh hwj-gowork-112:benzhi-amd64 linux/amd64
./build_benzhi_docker.sh hwj-gowork-112:benzhi-arm64 linux/arm64
```

## 无网络运行验收

```bash
docker run --rm -it --network none hwj-gowork-112:benzhi-amd64 bash
# 容器内：
go version
go env GOTOOLCHAIN GOPROXY GOMODCACHE GOCACHE
go test ./...
go vet ./...
go build ./...
```

依赖在镜像构建期通过 `go mod download` 写入模块缓存，运行验收全程无需网络。

## 优雅关闭

服务监听 SIGINT/SIGTERM：先停止接收新 HTTP 请求并等待在途请求完成
（最长 `SHUTDOWN_GRACE_SECONDS`），再停止后台作业调度器，最后关闭数据库。

## 后台作业

| 作业 | 说明 |
| --- | --- |
| weather.scan | 极端天气扫描：停运级观测自动下达停运命令（幂等键去重），预警级生成预警；窗口观测中断自动停运 |
| maintenance.timeout | 检修超时：超期工单标记 timeout 并生成预警 |
| window.expiry | 运营窗口临期：临期未就绪预警；超期运营窗口自动关闭；逾期未开窗计划窗口自动取消 |
| permit.expiry | 许可到期：超期许可标记 expired |
| job.retry | 失败作业重试：到退避时间的失败记录重新入队 |

作业执行记录持久化于 `job_runs` 表：服务重启时将遗留“执行中”记录恢复为
“待执行”并继续处理，失败记录按线性退避自动重试，无需任何外部状态。
