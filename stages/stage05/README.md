# Stage 05：Table / Schema / Codec

本阶段把 Stage 04 durable KV 组织成可验证的表模型，不引入 SQL、二级索引或事务。

## 已完成

- 独立、版本化 Codec：bool、int64、UTF-8 string、bytes、nullable bitmap、长度前缀和严格 trailing-byte 校验
- Schema 元数据持久化与版本校验，表内 Schema 列定义独立复制
- 碰撞安全的逻辑 row key，当前格式使用 row/v2；有符号 int64 保持数值序，string/bytes 保持字典序
- Insert/Get/Update/Delete，以及 ErrDuplicateKey、ErrNotFound、ErrSchemaMismatch、ErrPrimaryKey、ErrRowConflict
- 多个 Table handle 共享同一 KV 时的进程内互斥
- 兼容两个未版本化的历史 row key 格式；通过行值中的主键确认归属，避免整数符号位翻转导致的误读、错误去重及误修改
- durable KV 重启恢复、Codec round-trip、边界错误、并发唯一性和 key ordering 测试

## 历史行键兼容

- PR #19：`row/`，Int64 原始大端编码，String/Bytes 长度前缀。
- PR #20：`row/`，Int64 翻转符号位，String/Bytes 有序转义。
- PR #21：新行写入 `row/v2/`，保持有序编码。

两个历史格式共用命名空间，因此仅凭键存在不能确认逻辑主键。CRUD 在共享互斥锁内检查所有不同候选键，并解码行值核对主键。归属于另一个主键且符合其历史编码的候选键不算命中。同一逻辑主键存在多个物理副本、主键与物理键不一致时返回 `ErrRowConflict`；解码错误继续返回 Codec 错误。遇到这些错误不写入或删除数据。已有历史行的 Update 保持原物理键；只有新 Insert 使用 v2。

本机制不是数据迁移或修复工具。它不能恢复早期实现已经覆盖或删除的数据，也不支持旧版本与新版本同时写入。同一 KV 对象上的多个 Table handle 共享进程内互斥锁；不同 KV 对象、不同进程、绕过 Table 的直接 KV 写入不在保证范围内。

## Codec 与 Schema 边界

String 必须是合法 UTF-8，Bytes 可保存任意字节；拒绝超出 uint16 的列数、非零的未使用 null 位以及超过剩余输入的字段长度。原有合法编码不变。`Open` 和 `Schema()` 复制列定义；共享锁保护 Schema 元数据初始化和 CRUD。旧版非法行返回错误，不进行隐式修复。

Go 1.27.4 隔离验收已通过普通测试、race、vet、Stage 05 重复测试及 386 Codec 测试；另使用 PR #19、#20 的真实历史代码各生成 15 行 WAL 并完成升级检查。复现见 [教程](../../docs/tutorial/stage-05-table.md)。这是修订候选的本地验收，不是已合并的 CI 结果。

## 明确边界

本阶段不实现二级索引、范围扫描、事务 API、SQL parser、B+Tree 节点序列化或跨进程锁。范围扫描属于 Stage 06 索引阶段；事务和并发控制分别属于 Stage 07/08。

## 验收命令

```sh
go test ./...
go test -race ./...
go vet ./...
```

原始 `stage-05-table` 指向 `40e0c601a7cd4347088d7b16cdf5b6d0573adf20`。维护者批准此次例外：修复 PR 及合并后的主线通过验收后，删除原标签并从验收通过的提交重新创建 `stage-05-table`。该操作不改变其他阶段标签；重新冻结后继续遵循标签不可变规则。
