# Stage 04：WAL 与恢复

本阶段从 stage-03-pager 开始，设计并实现 append-only WAL。第一版只持久化逻辑 KV mutation 和 commit record，不序列化 B+Tree 节点。

验收重点：记录格式、CRC、序列号、提交边界、尾部截断、未提交记录丢弃、损坏记录报错和恢复幂等。

当前只提交设计与失败矩阵，具体 writer/recovery 实现将在后续 PR 中完成。