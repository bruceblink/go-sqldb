# Stage 05：Table / Schema / Codec

本阶段把 durable KV 组织成可验证的表模型，但不引入 SQL、二级索引或事务。

## 设计边界

- table 依赖 Stage 01 的 KV contract 和 Stage 04 的 durable KV，不让 KV 认识行结构。
- Schema 描述固定列、类型、nullable 和版本；Codec 只负责确定性编码/解码。
- 主键是表 API 的唯一定位方式，编码必须可排序且不能与元数据 key 冲突。
- 逻辑 key 采用 table/<table-name>/row/<encoded-primary-key>；表定义和行数据使用不同前缀。
- Insert 遇到重复主键返回 ErrDuplicateKey，Get/Update/Delete 找不到行返回 ErrNotFound。
- Update 不允许修改主键；schema 版本不匹配必须显式报错。

## 计划接口

后续实现将提供：

- Column{Name, Type, Nullable}
- Schema{Name, Version, PrimaryKey, Columns}
- 独立 Codec.Encode/Decode
- Table.Insert/Get/Update/Delete

第一版只支持确定性基础类型：bool、有符号整数、UTF-8 字符串和 bytes。浮点、嵌套结构和自动 schema migration 延后。

## 验收矩阵

- 各字段类型和 nullable round-trip
- 截断、未知类型、版本不匹配和 trailing bytes 明确报错
- 主键唯一性、空主键、二进制安全和字典序编码
- Update 不改变主键
- 删除不存在行和读取不存在行返回 ErrNotFound
- durable KV 重启后表定义和行数据完整恢复
- 编码器不暴露内部 buffer，go test -race ./... 通过

本阶段不实现二级索引、范围查询、事务 API、SQL parser 或 B+Tree 节点序列化。
