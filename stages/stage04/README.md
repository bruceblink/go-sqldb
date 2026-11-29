# Stage 04：WAL 与恢复

本阶段从 stage-03-pager 开始，设计并实现 append-only WAL。第一版只持久化逻辑 KV mutation 和 commit record，不序列化 B+Tree 节点。

## 已实现

- 固定 header：magic、版本、记录类型、flags、单调递增 sequence、事务号和 payload 长度
- mutation 与 commit record，以及 CRC32 完整性校验
- 只重放拥有完整 commit record 的事务，未提交 mutation 会被丢弃
- 尾部部分记录按崩溃恢复语义忽略，完整记录损坏、版本错误、序列号回退和提交计数错误返回错误
- writer 关闭后重新打开 WAL 时，从已有完整记录恢复 sequence，避免追加记录复用旧 sequence

## 验收重点

记录格式、CRC、序列号、提交边界、尾部截断、未提交记录丢弃、损坏记录报错和恢复幂等。本阶段同时提供 `durablekv`：它组合 Stage 01 的内存 KV 与 WAL，在提交并同步日志后更新内存状态，打开时只重放已提交事务。测试覆盖重复恢复、删除和未提交尾部。下一步将补充更细粒度的故障注入与持久化边界测试。
