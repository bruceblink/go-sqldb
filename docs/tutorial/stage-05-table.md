# Stage 05：表、Schema 与 Codec

## 为什么先做表模型

Stage 04 已经能可靠保存逻辑 KV mutation。下一步不能直接加入 SQL，因为 SQL 会掩盖“行如何编码、主键如何定位、schema 如何演进”这些数据库基础问题。本阶段只解决一件事：把一行结构化数据稳定地映射到一个 KV key/value。

## 分层

    Table API
      -> logical row key + primary-key validation
      -> Schema + Codec
      -> durable KV

Codec 是独立组件。KV 只接收 []byte，因此可以单独测试编码确定性、版本校验和输入复制语义。

## 编码约定

- value 以 magic、codec version、schema version 开头
- 字段按 schema 顺序编码
- 每个可变长度字段使用明确长度前缀
- nullable 字段先写 null bitmap，再写非空字段
- 解码必须消费全部输入，拒绝 trailing bytes
- 主键编码使用长度/类型边界，避免 1|23 与 12|3 产生碰撞
- 行 key 使用固定前缀 table/<name>/row/，元数据使用独立的 table/<name>/schema

这些约定先追求可解释和可验证，不追求压缩率。后续索引阶段再讨论排序编码和范围扫描。

## 失败语义

- ErrDuplicateKey：Insert 已存在主键
- ErrNotFound：Get、Update 或 Delete 目标不存在
- ErrSchemaMismatch：schema 名称或版本不匹配
- ErrDecode：magic、版本、类型、长度、null bitmap 或 trailing bytes 错误
- Update 的主键来自 API 参数，行内容中的主键变化必须拒绝

## 分阶段提交

先提交本设计和失败矩阵，再提交独立 Codec，再接入 Table，最后用 durable KV 做重启验收。只有所有测试和 race 检查通过，才创建 stage-05-table tag。
