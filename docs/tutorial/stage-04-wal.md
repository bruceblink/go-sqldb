# Stage 04：WAL 与恢复设计

本阶段选择 append-only WAL，先持久化逻辑 KV mutation，不把 B+Tree 节点序列化和页布局提前混入。Stage 03 只提供固定页与 PageCache，因此 Stage 04 的目标是定义可验证的日志提交边界。

## 设计选择

每条记录包含 magic、版本、类型、序列号、事务/提交 ID、key 长度、value 长度、payload 和 CRC32。记录按顺序追加，提交由独立 commit record 标记。恢复只重放完整且已提交的批次。

选择 append-only WAL 的原因：实现路径短、故障注入容易、能清楚区分“写入日志”“日志 Sync”和“内存应用”。代价是后续必须增加 checkpoint/compaction。

## 恢复规则

- 完整 mutation 但没有对应 commit record：丢弃。
- commit record 完整且 CRC 正确：按序重放该批次。
- 文件尾部只有部分记录：视为正常崩溃尾部，截断到最后一个完整记录。
- 中间记录 CRC 错误、版本未知或长度越界：返回明确错误，禁止静默跳过。
- 序列号重复、倒退或 commit 引用未知 mutation：返回错误。
- 恢复必须幂等，重复打开不能重复产生不同状态。

## 验收矩阵

| 故障点 | 预期 |
| --- | --- |
| mutation payload 中间截断 | 丢弃未提交批次 |
| commit payload 中间截断 | 丢弃该批次 |
| commit Sync 后、应用内存前崩溃 | 重放已提交批次 |
| 应用内存后、下一批提交前崩溃 | 只保留前一批 |
| CRC 损坏 | 明确报错 |
| 重复恢复 | 状态一致，不重复应用 |

## 边界

本阶段暂不实现事务 API、并发控制、B+Tree 页编码、checkpoint 或日志压缩。下一步先实现编码器、writer、recovery reader 和故障注入测试，再接入 Stage 01 KV 契约。