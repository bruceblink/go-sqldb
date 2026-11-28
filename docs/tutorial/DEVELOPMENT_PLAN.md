# go-sqldb 完整开发计划：从零实现数据库

> 目标：把当前“固定 Row + Pager/B+Tree + SQL + HTTP”的示例项目，重构为一个可以逐阶段阅读、运行、测试和回退的数据库学习工程。
>
> 参考路线：Build Your Own Database From Scratch in Go 的主线是 B+Tree → 持久化 → 表/范围/索引 → 事务/并发 → SQL。本文将其改造成适合本仓库的 PR 和 tag 工作流。

## 1. 最终目标与非目标

### 最终目标

完成一个教学型、单进程、嵌入式数据库，具备：

- 可解释的 KV 存储和有序范围扫描；
- B+Tree 索引与节点分裂/删除；
- 固定页和缓存管理；
- WAL 或等价的提交/恢复机制；
- 表、Schema、主键和二级索引；
- 原子事务、回滚和明确的隔离边界；
- 可复现的并发控制实验；
- 受控 SQL 子集和查询执行器；
- 最后才提供 CLI/HTTP 适配。

### 非目标

本项目不追求生产数据库特性：不做分布式共识、在线 DDL、完整 SQL-标准、跨进程高并发、复杂优化器或生产级权限系统。所有超出范围的能力都记录为后续研究题，而不是隐式混入主线。

## 2. 架构重构原则

旧代码保留为 legacy baseline，不在旧 HTTP 链路上继续堆功能。新主线遵循单向依赖：

```text
KV contract
  → B+Tree
  → Pager / page cache
  → durable KV / recovery
  → table / schema / codec
  → secondary index / range
  → transaction
  → concurrency control
  → SQL parser
  → query engine
  → CLI / HTTP adapters
```

约束：

1. 存储层不能导入 SQL、HTTP 或业务 Row。
2. 每一阶段只引入一个主要概念。
3. 阶段接口稳定后，下一阶段替换实现而不是复制一套隐式逻辑。
4. 先建立单线程正确性，再加入恢复、事务和并发。
5. 性能优化必须有基准和对照，不以锁或缓存掩盖错误。

## 3. 阶段与 tag 设计

| 阶段 | 建议 tag | 主要产物 | 必须回答的问题 |
| --- | --- | --- | --- |
| 00 | stage-00-legacy | 当前旧实现快照 | 旧系统到底有哪些语义和缺陷？ |
| 01 | stage-01-memory-kv | 内存 KV + Iterator | key/value 的最小契约是什么？ |
| 02 | stage-02-btree | 内存 B+Tree | 查找、叶链、分裂和删除如何保持有序？ |
| 03 | stage-03-pager | 固定页 + PageCache | 内存结构如何映射到文件页？ |
| 04 | stage-04-durable-kv | WAL/提交与恢复 | 崩溃发生在写入中间时如何恢复？ |
| 05 | stage-05-table | Schema、Codec、主键 | 行数据如何从 KV 中组织出来？ |
| 06 | stage-06-index | 二级索引与范围 | 索引如何与主表保持一致？ |
| 07 | stage-07-transactions | Begin/Commit/Rollback | 多个写入如何原子地提交？ |
| 08 | stage-08-concurrency | 冲突检测/隔离实验 | 并发读写的正确边界是什么？ |
| 09 | stage-09-sql-parser | SQL tokenizer/parser | SQL 语法如何映射到受控 AST？ |
| 10 | stage-10-query-engine | Volcano operators | AST 如何变成可测试的执行计划？ |
| 11 | stage-11-cli | CLI 工具 | 如何在不污染核心层的情况下使用数据库？ |
| 12 | stage-12-http | HTTP adapter | 如何把已有 HTTP 能力变成最后一层适配？ |

Tag 是教学快照，不代表 semver 发布版本。每个 tag 必须指向一个已合并、CI 通过的 commit，且 checkout 后可以独立运行该阶段的测试。

## 4. 各阶段详细计划

### Stage 00：Legacy baseline

**任务**

- 固定当前旧实现、旧测试、已知缺陷和迁移说明。
- 不再向旧 handler 增加新数据库能力。
- 为后续行为差异建立记录：固定 Row、旧 INSERT/SELECT、分页边界、并发测试。

**出口条件**

- `go test ./...` 和 `go test -race ./...` 通过。
- 文档明确旧实现仅供对照，不是新架构依赖。

### Stage 01：Memory KV

**任务**

- 定义 `Store`、`Iterator` 和错误语义。
- 实现 Get/Set/Delete、半开区间 `[start,end)` 扫描。
- 明确复制语义：调用方不能修改存储内部 buffer。
- 使用快照迭代器，不让用户代码持有内部锁。

**测试**

- CRUD、空 key、覆盖写、删除不存在 key。
- 排序、边界、空范围。
- 输入/输出 aliasing。
- race 测试。

### Stage 02：B+Tree

**任务**

- 用固定小阶数实现内存 B+Tree，故意让 split 很容易触发。
- 先做 leaf lookup/insert/scan，再做内部节点和 root split。
- 最后做 delete、合并和再平衡。
- 保留 Stage 01 的 Store 接口，让上层看不到节点细节。

**测试**

- 顺序、逆序、随机插入。
- 每次操作与 Go map + sorted keys 模型对照。
- 根分裂、多层分裂、叶链连续性。
- 删除后无重复、无丢失、范围结果完整。
- 每个失败测试记录树形不变量，而不是只记录最终数量。

### Stage 03：Pager

**任务**

- 定义页大小、页号、文件头和页编码。
- 实现 PageCache：GetPage、NewPage、Dirty、Flush、Close。
- 明确 cache miss、EOF、空页和页号越界语义。
- 将 B+Tree 节点序列化为页，暂不引入事务。

**测试**

- 空文件初始化。
- 单页/多页读写。
- close/reopen 保留页内容。
- 脏页刷盘失败、文件截断、非法页号。
- 使用临时目录，禁止测试依赖固定本地路径。

### Stage 04：Durable KV / Recovery

**任务**

- 选择 append-only WAL 或 copy-on-write + commit record，并在文档中解释取舍。
- 定义日志记录格式、校验和、序列号和提交边界。
- 实现正常恢复、尾部截断恢复和未提交记录丢弃。
- 将“刷盘成功”与“内存已修改”分开建模。

**测试**

- 写入后正常重启。
- 每个日志边界截断后重启。
- 重复恢复幂等。
- 损坏校验和明确报错，不静默返回错误数据。

### Stage 05：Table / Schema

**任务**

- 设计独立 Codec，不再让 KV 认识 `node.Row`。
- 支持固定字段类型、nullable 规则和主键编码。
- 用 `table/<name>/row/<primary-key>` 之类的逻辑 key 组织记录。
- 提供 Insert/Get/Update/Delete，定义 duplicate key 和 not found。

**测试**

- 编码 round-trip、字段边界、版本不匹配。
- 主键唯一性、更新不改变主键。
- 重启后完整恢复表数据。

### Stage 06：Secondary Index / Range

**任务**

- 先实现单字段二级索引，再讨论复合索引。
- 规定主表写入与索引写入的原子边界。
- 支持按主键和索引范围扫描。
- 设计索引重建命令用于验证一致性。

**测试**

- 插入、更新、删除后的索引一致性。
- 重复索引值、多行命中、空范围。
- 故障注入后索引重建结果与主表一致。

### Stage 07：Transactions

**任务**

- 定义 Begin、Get、Set、Delete、Commit、Rollback。
- 先做单线程原子性和回滚，再把提交记录接到 durable layer。
- 明确读己写、重复提交、提交失败和关闭未提交事务语义。
- 不在此阶段直接引入 HTTP request context。

**测试**

- 全部提交、全部回滚、部分写入失败。
- 崩溃发生在 commit record 前后。
- 重复 commit/rollback 的错误语义。

### Stage 08：Concurrency Control

**任务**

- 选择并记录模型：先用单写者 + 多读者或 optimistic validation，后续再实验 MVCC。
- 将锁放在事务/数据版本边界，不把 Table mutex 当作最终方案。
- 明确读冲突、写写冲突、快照可见性和 starvation 行为。
- 继续使用 `go test -race`，但 race detector 不等于事务正确性证明。

**测试**

- 并发读读、读写、写写。
- 冲突事务的确定性重试/失败。
- 模型测试和长时间压力测试分开。
- goroutine、文件句柄和后台任务无泄漏。

### Stage 09：SQL Parser

**任务**

- 从现有 parser 中抽离 lexer、AST 和 parser package。
- 先支持 SELECT/INSERT/UPDATE/DELETE 的最小子集。
- 受控解析比较运算、AND/OR、LIMIT，不使用 `types.Eval` 执行用户表达式。
- 错误包含位置和期望 token。

**测试**

- golden AST、非法 token、缺失子句、列数不匹配。
- 字符串引号和转义。
- SQL 输入永远不能绕过 planner 直接调用内部函数。

### Stage 10：Query Engine

**任务**

- 将 AST 转为 Scan/Filter/Project/Limit/Insert operators。
- 每个 operator 定义输入、输出、关闭和错误传播。
- planner 只依赖 transaction/table 接口，不直接访问 Pager。
- 先正确执行，再加入主键/索引选择。

**测试**

- operator 单测、组合测试和端到端查询。
- LIMIT 提前结束时无 goroutine 泄漏。
- 取消和错误传播可观测且可重复。

### Stage 11：CLI

**任务**

- 用 CLI 展示 Stage 10 能力，支持打开数据库、执行一条语句、退出。
- CLI 只做参数、输出和生命周期管理。
- 不把 CLI 的全局状态放回存储层。

### Stage 12：HTTP adapter

**任务**

- 将现有 `/query`、`/exec` 改成调用 query engine/transaction。
- 每个请求创建自己的 execution state 和 context。
- 统一 HTTP status、错误 JSON 和超时/取消。
- 将并发测试放在 adapter 层，不再用 HTTP 测试证明底层 B+Tree 正确性。

## 5. PR 与 tag 工作流

每个阶段采用以下固定流程：

1. 从上一个阶段 tag 创建 `stageNN/<short-name>` 分支。
2. 先提交该阶段 README、接口和失败测试，再提交实现。
3. PR 描述必须写清：不变量、已知限制、测试命令和未解决问题。
4. GitHub Actions 必须通过 `go test ./...`、`go test -race ./...`；持久化阶段额外跑故障恢复测试。
5. 完成一次自审，确认没有跨阶段依赖或把未来能力偷偷引入。
6. 以 rebase 合并 PR。
7. 合并 commit 冻结后创建对应 tag。
8. 下一阶段只能从已冻结 tag 开始，禁止直接从未验收分支继续。

如果某一阶段失败：保留失败分支和测试作为教学材料，不移动已有 tag；修复通过新 PR 后创建新的修订 tag，例如 `stage-02-btree-r1`。

## 6. CI 与质量门槛

### 所有阶段

- `go test ./...`
- `go test -race ./...`
- `go vet ./...`
- 格式化检查
- 测试不依赖网络、时钟和本机固定路径

### 持久化阶段

- 临时目录隔离
- 重启测试
- 截断/损坏/故障注入
- 文件句柄和 goroutine 清理

### 事务/并发阶段

- 确定性模型测试
- race detector
- 超时和取消测试
- 禁止用增加 timeout 掩盖死锁或泄漏

## 7. 迁移策略

旧目录暂时保留到 Stage 12 完成，用于对照和回归；新代码放在 `stages/stageNN` 或最终收敛到清晰的 `internal/` package。每个阶段完成后记录：

- 哪些旧 API 不再兼容；
- 哪些行为是有意改变；
- 如何从旧代码定位到新实现；
- 旧代码何时删除。

建议在 Stage 05 之后停止扩展旧 `node.Row`，在 Stage 10 之后把旧 `main.go` 标记为 legacy，在 Stage 12 验收后再删除旧 HTTP/SQL 链路。

## 8. 当前执行顺序

当前已完成：

- PR #4：阶段化教程和架构边界；
- PR #5：Stage 01 内存 KV；
- PR #2/#3：旧实现并发测试和同步修复。

下一步：

1. 创建 `stage-00-legacy`、`stage-01-memory-kv` 纯 tag；
2. 实现 Stage 02 B+Tree，优先完成 leaf、split、range scan；
3. 为 Stage 02 增加随机模型测试和树不变量检查；
4. 再进入 Pager，不把未解决的大规模 split 缺陷带入持久化阶段。
