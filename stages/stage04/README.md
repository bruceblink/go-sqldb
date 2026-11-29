# Stage 04：WAL writer 与 recovery

本阶段实现设计文档中定义的最小 append-only WAL。

- 固定 header、版本、类型、序列号、事务号、长度字段和 CRC32。
- Append 写入 mutation，Commit 写入独立 commit record。
- Replay 只应用拥有完整 commit record 的 mutation 批次。
- 文件尾部部分记录按崩溃尾部处理并忽略；完整记录 CRC 错误明确报错。
- 当前不包含 checkpoint、事务 API、并发控制和 B+Tree 页编码。