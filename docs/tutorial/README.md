# 从零实现数据库：分阶段教程

完整开发计划见 [`DEVELOPMENT_PLAN.md`](DEVELOPMENT_PLAN.md)。

本项目不再把“能运行的数据库”和“学习数据库原理的代码”混在同一层。主线按可验证的里程碑推进，每个里程碑都对应一个 Git tag。

## 教程原则

1. 每一阶段只引入一个核心概念。
2. 每一阶段都有独立测试和运行说明。
3. 阶段之间用稳定的接口衔接，而不是一次性重写所有模块。
4. 先实现正确性，再讨论性能、并发和 SQL。
5. 任何未完成能力都明确写进该阶段的限制，不用“看起来支持”掩盖缺陷。

## 阶段地图

| Tag | 模块 | 学习目标 | 验收 |
| --- | --- | --- | --- |
| `stage-01-memory-kv` | 内存 KV | key/value、排序、范围扫描 | CRUD + 顺序扫描 |
| `stage-02-btree` | B+Tree | 节点、分裂、查找、删除 | 随机操作模型测试 |
| `stage-03-pager` | Pager | 固定页、缓存、刷盘 | 重启后数据一致 |
| `stage-04-durable-kv` | 持久化 KV | WAL/提交边界/恢复 | 截断日志恢复 |
| `stage-05-table` | 表模型 | Schema、主键、编码 | 插入、查找、重启恢复 |
| `stage-06-index` | 索引 | 二级索引、索引一致性 | 更新/删除索引校验 |
| `stage-07-tx` | 事务 | 原子提交、回滚、快照 | commit/abort 测试 |
| `stage-08-concurrency` | 并发控制 | 冲突检测、隔离边界 | race + 并发模型测试 |
| `stage-09-sql-parser` | SQL Parser | 词法、语法、错误恢复 | 语法快照测试 |
| `stage-10-query-engine` | 查询执行 | 扫描、过滤、投影、LIMIT | 端到端查询测试 |
| `stage-11-http` | HTTP 适配 | 将数据库能力暴露为 API | httptest + race |

## 如何学习某个阶段

```bash
git checkout stage-02-btree
go test ./...
go test -race ./...
```

阶段 tag 是不可变的教学快照。新实现先在分支和 PR 中完成，验收通过后再创建 tag。Stage 02 的详细实现说明见 [`stage-02-btree.md`](stage-02-btree.md)，Stage 03 的详细实现说明见 [`stage-03-pager.md`](stage-03-pager.md)，Stage 04 的设计说明见 [`stage-04-wal.md`](stage-04-wal.md)，Stage 05 的设计说明见 [`stage-05-table.md`](stage-05-table.md)。主分支只接收已经通过前一阶段契约的代码。

## 与 Build Your Own Database 的关系

本路线借鉴其由底向上的顺序：先索引结构，再持久化，再表和查询，最后才加入事务、并发与 SQL。这里保留 HTTP 作为最后一层适配，而不是让 HTTP handler 反向决定存储结构。
