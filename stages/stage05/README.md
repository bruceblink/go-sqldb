# Stage 05：Table / Schema / Codec

本阶段把 Stage 04 durable KV 组织成可验证的表模型，不引入 SQL、二级索引或事务。

## 已完成

- 独立、版本化 Codec：bool、int64、UTF-8 string、bytes、nullable bitmap、长度前缀和严格 trailing-byte 校验
- Schema 元数据持久化与版本校验
- 碰撞安全的逻辑 row key，当前格式使用 row/v2；有符号 int64 保持数值序，string/bytes 保持字典序
- Insert/Get/Update/Delete，以及 ErrDuplicateKey、ErrNotFound、ErrSchemaMismatch、ErrPrimaryKey
- 多个 Table handle 共享同一 KV 时的进程内互斥
- 兼容 Stage 05 早期实现的 v1 row key，避免升级后旧行不可读或重复插入
- durable KV 重启恢复、Codec round-trip、边界错误、并发唯一性和 key ordering 测试

## 明确边界

本阶段不实现二级索引、范围扫描、事务 API、SQL parser、B+Tree 节点序列化或跨进程锁。范围扫描属于 Stage 06 索引阶段；事务和并发控制分别属于 Stage 07/08。

## 验收命令

```sh
go test ./...
go test -race ./...
go vet ./...
```

冻结前必须确认所有命令通过，并从本阶段合并 commit 创建不可变的 stage-05-table tag。
