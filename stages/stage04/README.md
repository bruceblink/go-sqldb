# Stage 04：WAL 与恢复

本阶段从 stage-03-pager 开始，设计并实现 append-only WAL。第一版只持久化逻辑 KV mutation 和 commit record，不序列化 B+Tree 节点。

## 已实现

- 固定 header：magic、版本、记录类型、flags、单调递增 sequence、事务号和 payload 长度
- mutation 与 commit record，以及 CRC32 完整性校验
- 只重放拥有完整 commit record 的事务，未提交 mutation 不参与恢复结果
- `Open` 与 `Replay` 共享记录扫描及事务计数校验；完整记录的 CRC、版本、类型、序列号或提交计数错误均返回错误
- `Replay` 只读，不修改 WAL；`Open` 在校验完整前缀后，将残缺尾部物理截断到最后一条完整记录的结束偏移，并执行 `Sync` 后才允许追加
- writer 重新打开时，从所有保留的完整记录（包括未提交 mutation）恢复 sequence，避免重复编号；sequence 耗尽时拒绝写入

## 恢复规则与边界

`scan` 返回最后一个有效记录的结束偏移、sequence 和未提交事务集合。完整但未提交的 mutation 可能与已提交事务交错，因此不能简单截断到最后一个 commit record。它们留在 WAL 中，但不会被重放或被恢复成可提交的 writer 状态。重新打开后，存在未提交记录的事务 ID 不得复用（`Append` 返回 `ErrCommit`）；调用者必须为新事务选择其他 ID。已经完整提交、没有遗留 mutation 的 ID 可以复用。这里不实现事务 ID 分配器或回滚记录。

截断恢复针对 EOF 处不完整记录：剩余字节不足 header，或完整 header 声明的记录长度超过剩余字节。若完整记录校验失败则直接报错，不自动删除。当前格式没有独立 header CRC，无法可靠区分损坏的长度字段与真正的尾部截断；不保证任意介质损坏均能被识别。`Replay` 返回错误后，调用者必须丢弃部分重建的状态。

调用方需保证一个 WAL 文件只有一个活动 writer，并避免在扫描过程中外部修改文件。扫描目前读取整个文件。`Commit` 写入提交记录但不执行刷盘；调用者须在确认持久化前检查 `Sync` 的结果。如果发生写入错误，应停止使用当前 writer，关闭后重新执行恢复。此阶段不实现跨进程锁、checkpoint、日志压缩、事务 API、并发控制、B+Tree 页编码或新建文件的目录级 fsync。

## 验收重点

记录格式、CRC、序列号、提交边界、尾部截断、未提交记录丢弃、损坏记录报错和恢复幂等。`wal/recovery_test.go` 覆盖正常重启追加、独立进程退出后恢复、逐字节截断再追加、完整坏记录不截断、未提交事务 ID 隔离、KV 重放幂等与 sequence 耗尽。本阶段同时提供 durablekv，组合 Stage 01 内存 KV 与 WAL，提交并同步后更新内存。

在仓库根目录使用配置的 Go 工具链运行：

```sh
go test ./stages/stage04/wal
go test -race ./stages/stage04/wal
go vet ./stages/stage04/wal
```

## I/O 故障边界

Append、Commit 或 Sync 的 I/O 错误使 writer 停止后续写入；短写视为错误。Durable KV 在日志同步成功之前不修改内存，失败后拒绝后续写操作。Get 仍返回最后确认的内存状态，不代表磁盘实际状态。Sync 失败时提交结果未知，关闭并重新打开后以有效日志为准。故障注入测试模拟部分写入和同步错误，不等同于真实断电测试。
