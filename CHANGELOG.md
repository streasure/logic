# Changelog

logic SDK（根包 `github.com/streasure/logic`）与 logicserver 服务的版本记录。
版本规则与 tag 流程见 [README「版本治理」](README.md#版本治理)（依赖当前一律
本地 `replace`，**不做 `replace => require` 切换**）；
导出面兼容性由 `scripts/apidiff.sh` 对最近 tag 自动检查（纪律 = additive-only，
`internal/*` 不在导出面内）。

## [Unreleased]

### Added

- 存储层接入（MySQL + Redis 替换内存 userStore）：
  - `internal/store`：cache-aside 编排（读：缓存命中直回 / 未命中读 MySQL 回填 /
    Redis 故障降级直读；建号写穿 + 并发首登竞态以落库者为准），实现
    `handler.UserStore`（消费方定义接口，handler 不感知存储）
  - `internal/dmodel`（`user_profile` 表，ugorm）、`internal/rmodel`（档案缓存，
    uredis 实例 `rdb` / db 2，键前缀 `{belong}/{serverType}:{zone}`）
  - 配置新增 `redis`/`db`/`storage.cacheTtl`（0 = 关缓存），缺段加载期失败；
    组合根 `component.Container` 装配，建库建表脚本 `sql/`（不 AutoMigrate）
  - 存储故障登录拒绝回 `LoginCodeStorageError=500`（依赖 protocol additive
    `aac1a60`），不建号不改绑；`Count` 失败降级 -1 仅影响日志
- `ServiceOption` 增 `WithGRPCWindowSize(n)`（`b0ededa`）：gRPC 流控窗口，`<=0`
  不生效（默认 524288）；配置项 `grpcWindowSize`（0 = SDK 默认，负值启动期报错）
- 观测端点挂 pprof（`b0ededa`）：`metrics.New` 增 `Option`，`WithPprof(true)` 时
  挂 `/debug/pprof/` 等只读 GET 路由（405 与 `/counters` 同策略）；配置项
  `pprof`（默认 false，随 `metricsAddr` 同 host）
- 登录业务真实化（`c0da6b1`）：`internal/handler/userstore.go` 内存账号仓——
  userId 必填校验、内存建号（昵称=账号）、`LoginAck.user` 回快照
- 登录失败语义（`9b19d20`）：缺 userId 回 `LoginAck{code=400, message}`（依赖
  protocol `LoginAck.code/message` additive + `protocol/logic/codes.go` 常量），
  不再沉默不回包；成功路径 `code=0`
- 架构文档补 §9 logic 实例故障契约（`f6ff501`：断流-重拨-队列补发-重登补状态，
  无跨实例重路由、无热迁移）

### Changed

- `JoinGroup` 增每会话组数上限 256：超限新组拒绝返回 0 且不建组条目，已在组内
  幂等重入不占名额——防随机 groupID 让 `groups`/`sessionGroups` 无界膨胀到断连
  才清；腾名额（LeaveGroup/Offline）后恢复。契约文档同步 sgate `docs/logic-guide.md`
- Kick 缺省命令改引 `protocol.CmdUserOffline`（`02ca869`）：wire 常量单一权威
  归 protocol 仓，行为不变

### Removed

- `ServiceConfig.DispatchWorkers` / `DispatchChSize`（`907f1e3`，**SDK 破坏性
  变更**）：分发工作协程池从未实现的死字段（全仓零引用），实际模型为每流单
  recv goroutine 同步串行分发；消费方零引用，sgate `docs/logic-guide.md` 字段
  清单同轮修复（`927bf6b`）、bench/tools 编译验证绿。apidiff 报 removed 属预期
  （规则 4 三条件已满足）

### Fixed

- 登录应答回显网关注入 fullUUID（`0e4968c`）：`LoginAck.user_key` 用
  `ctx.UserUUID` 而非裸 userId，修复网关身份改绑/重复登录踢旧连接缺陷

## [v0.1.0] - 2026-11-19

首个基线 tag：SDK 导出面 + logicserver 骨架（sgate `docs/logicserver-design.md` 阶段 1~3）冻结。

### Added

- SDK 自 sgate `internal/logic` 迁出独立成仓（`994735b`）：
  - 装配与生命周期：`NewService` + `Service.Start|Run|Stop`、`NewServer`、`NewDialer`、
    `ServiceOption`（`WithEtcd` / `WithGateways` / `WithListenPort` / `WithServiceID` /
    `WithServiceName` / `WithServerType` / `WithZone` / `WithShardCount` / `WithReliability`）、
    `ServerOption`（`WithServerID` / `WithStreamChSize` / `WithStreamSendTimeout` / `WithReliableConfig`）
  - 上行：`RegisterProto` + `ProtoHandler` + `logic.Context`；用户/分组
    （`RegisterUser` / `JoinGroup` / `LeaveGroup` / `SendToUser` / `SendToGroup` /
    `Broadcast` / `Kick` / `Offline` 等）
  - 下行与可靠推送：`PushToConnection`、`PushReliable` + `ReliabilityConfig` +
    `PendingReliable`、`PushMetrics.GetSnapshot`
- `ServiceOption` 增 `WithBelong` 与 `WithEtcdEndpoints`（`8ea8750`：logicserver 显式
  belong + 多 etcd 端点，注册与发现同源）
- logicserver 服务 `cmd/logicserver`：
  - 阶段 1（`8ea8750`）：最小可运行骨架——`internal/config`（显式传参、无包级状态）、
    `internal/handler`（LoginGate 入组 + LoginReq/LoginAck 应答）、`config/*.yaml`
  - 阶段 2（`68d6b59`）：配置 4 件套（常规/压测 × logicserver/tlog）、`scripts/`
    （start.bat / start-linux.sh / signal-helper.ps1）、`docs/architecture.md`、README 运行说明
  - 阶段 3（`7050dc1`）：`internal/metrics`（`/healthz` `/readyz` `/counters`）、
    `internal/probe` readiness 三态、handler drain 门、组合根信号/drainWait 优雅停机、
    `ports.metricsAddr` / `drainGrace` 配置
- 发版治理（本次）：`CHANGELOG.md`（本文件）、`scripts/apidiff.sh` 导出面兼容性门禁、
  README「版本治理」段
