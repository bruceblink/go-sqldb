# go-sqldb

> **联合开发说明（2026-12-02）**：本仓库保留为数据库实现、阶段源码和冻结测试输入的事实来源。后续数据库开发、实验适配、Guest 验收、CI、审查和合并统一由 [ForgeLab Database Systems Lab](https://github.com/bruceblink/forgelab/issues/16) 主导。本仓库不再单独维护独立开发路线；请以 ForgeLab 的 DBL 计划和 PR 作为后续进度入口。

从零实现数据库的 Go 教学项目。

本仓库已经从全新根提交开始，不再承载旧版固定 Row、旧 Pager/B+Tree、SQL parser 和 HTTP 示例的历史实现。新的主线按照“先存储、后持久化、再事务/并发、最后 SQL 与适配层”的顺序逐步构建。

## 学习目标

通过一组可 checkout 的阶段 tag，理解数据库从底层到上层的完整演进：

1. 内存 KV 与有序范围扫描
2. B+Tree 查找、叶链、分裂和删除
3. 固定页与 PageCache
4. WAL/提交边界和崩溃恢复
5. Table、Schema、Codec 与主键
6. 二级索引和范围查询
7. 原子事务与回滚
8. 并发控制与隔离边界
9. 受控 SQL Parser
10. Query Engine、CLI 和 HTTP Adapter

完整路线、每阶段的设计问题、不变量、测试和出口条件见：
[docs/tutorial/DEVELOPMENT_PLAN.md](docs/tutorial/DEVELOPMENT_PLAN.md)

教程入口见：
[docs/tutorial/README.md](docs/tutorial/README.md)

## 当前阶段：Stage 05 Table / Schema / Codec 已完成

当前已经冻结并发布 Stage 01 到 Stage 04：

- `stage-01-memory-kv`：内存 KV、复制语义和范围扫描
- `stage-02-btree`：B+Tree、叶链、分裂、删除和模型测试
- `stage-03-pager`：固定 4096 字节页、PageCache、Dirty/Flush/Sync
- `stage-04-durable-kv`：WAL、提交边界、崩溃尾部截断、重启 sequence 恢复、durable KV 和 I/O fail-stop

Stage 05 已完成设计、Codec、Table CRUD、主键排序编码、历史 row key 兼容和并发唯一性验收。设计说明见 [docs/tutorial/stage-05-table.md](docs/tutorial/stage-05-table.md)，实现位于 `stages/stage05/codec` 和 `stages/stage05/table`。

代码位置：

- `stages/stage01/kv`：Stage 01 内存 KV
- `stages/stage02/btree`：Stage 02 B+Tree
- `stages/stage03/pager`：Stage 03 Pager
- `stages/stage04/wal`：Stage 04 WAL 与恢复
- `stages/stage04/durablekv`：Stage 04 持久化 KV 组合

当前明确不包含：

- 二级索引和范围索引
- 事务与并发控制
- SQL parser、query engine、CLI 和 HTTP adapter

## 运行测试

需要 Go 1.27.4：

```bash
go test ./...
go test -race ./...
go vet ./...
```

只运行 Stage 04：

```bash
go test ./stages/stage04/...
go test -race ./stages/stage04/...
```

## 按阶段学习

阶段 tag 是不可变的教学快照。完成某一阶段后，先通过普通测试和 race 测试，再冻结 tag：

```bash
git checkout stage-03-pager
go test ./...
go test -race ./...
```

后续阶段依次为：

```text
stage-01-memory-kv
stage-02-btree
stage-03-pager
stage-04-durable-kv
stage-05-table
stage-06-index
stage-07-transactions
stage-08-concurrency
stage-09-sql-parser
stage-10-query-engine
stage-11-cli
stage-12-http
```

tag 不是生产版本号，而是可复现的学习节点。每个 tag 必须指向已经合并且 CI 通过的 commit。

## 目录结构

```text
.
├── .github/workflows/         # Go 1.27.4 测试和 race CI
├── docs/tutorial/              # 总计划、阶段说明和验收标准
├── stages/stage01/kv/          # 内存 KV
├── stages/stage02/btree/       # B+Tree
├── stages/stage03/pager/       # 固定页与 PageCache
├── stages/stage04/wal/         # WAL、恢复与故障边界
├── stages/stage04/durablekv/   # durable KV
├── stages/stage05/             # Table / Schema / Codec 已完成
├── go.mod
└── README.md
```

后续阶段继续放在 `stages/stageNN`，待接口稳定后再收敛到清晰的 `internal/` 包。

## 开发工作流

每个阶段遵循同一套流程：

1. 从上一个阶段 tag 创建阶段分支。
2. 先写阶段 README、接口和失败测试。
3. 实现最小正确版本，不提前引入后续层。
4. 通过 `go test ./...`、`go test -race ./...` 和 `go vet ./...`。
5. 提交 PR，完成自审后按 rebase 合并。
6. 合并 commit 冻结后创建阶段 tag。
7. 下一阶段只从已冻结 tag 开始。

如果发现缺陷，不移动已有 tag；用修复 PR 和修订 tag 保留失败与修复过程。

例外：维护者明确批准 Stage 05 的一次性同名标签重建，以修复历史行键兼容性缺陷。旧快照为 `40e0c601a7cd4347088d7b16cdf5b6d0573adf20`；仅在修复 PR 合并且主线 CI 通过后重新创建 `stage-05-table`。此例外不适用于其他阶段。

## 设计原则

- 存储层不依赖 SQL、HTTP 或业务 Row。
- 正确性优先于性能。
- 恢复和事务边界先于并发优化。
- race detector 不能替代事务模型测试。
- 不用增加超时掩盖死锁、泄漏或数据丢失。
- 每个阶段都明确“做什么”和“暂时不做什么”。

## 参考路线

本项目的阶段顺序参考：

- [Build Your Own Database From Scratch in Go](https://build-your-own.org/database/)

该教程的核心思想是从 B+Tree 和持久化开始，逐步构建表、索引、事务、并发和 SQL。本仓库将这条路线拆成更小、可测试、可 checkout 的 Go 学习阶段。
