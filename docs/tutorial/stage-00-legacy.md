# Stage 00：现状基线

当前主分支仍保留旧实现，作为重构前的可运行基线。它包含固定 Schema、Pager/B+Tree、简单 INSERT/SELECT、planner 和 HTTP 入口。

## 已确认的问题

- 存储结构和 SQL/HTTP 强耦合。
- B+Tree 大规模 split 与重启持久化缺少独立验收。
- 旧接口不能表达通用 key/value 或 range scan。
- 并发同步只解决了最外层 Table，不能替代后续事务模型。

## 本阶段的目的

这个 tag 不代表推荐的最终架构，只用于：

- 对比重构前后的行为；
- 保留可复现的历史代码；
- 让后续阶段可以明确声明“不兼容旧内部 API”。

## 验收

```bash
go test ./...
go test -race ./...
```

下一阶段从内存 KV 开始，不继续扩展旧 HTTP handler。
