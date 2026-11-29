# go-sqldb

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

## 当前阶段：Stage 03 固定页与 PageCache

当前已经在 Stage 02 B+Tree 之后实现固定页与文件缓存：

- 固定 4096 字节页和 PageID 文件偏移
- GetPage 按需加载并缓存页，NewPage 分配零页
- 修改后显式 Dirty，Flush 写回并执行 Sync
- Close 刷盘后关闭文件，重启可读取已写入页

代码位置：

- `stages/stage01/kv`：Stage 01 基线实现
- `stages/stage02/btree`：Stage 02 B+Tree 实现
- `stages/stage03/pager`：Stage 03 Pager 实现

当前明确不包含：

- WAL 和提交边界
- Schema、Table 和 SQL
- 事务与崩溃恢复
- HTTP 服务

## 运行测试

需要 Go 1.27.4：

```bash
go test ./...
go test -race ./...
go vet ./...
```

只运行 Stage 03：

```bash
go test ./stages/stage03/pager
go test -race ./stages/stage03/pager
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
├── .github/workflows/       # Go 1.27.4 测试和 race CI
├── docs/tutorial/            # 总计划、阶段说明和验收标准
├── stages/stage01/kv/       # Stage 01 内存 KV
├── stages/stage02/btree/    # Stage 02 内存 B+Tree
├── stages/stage03/pager/    # Stage 03 固定页与 PageCache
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
