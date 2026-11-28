# Stage 01：内存 KV

本阶段只解决一个问题：如何在不引入文件和 SQL 的情况下定义数据库最小的 key/value 语义。

## 实现

- Get、Set、Delete
- 半开区间 [start, end) 的有序扫描
- 输入和输出均复制，调用方不能修改内部状态
- 扫描器使用快照，不持有锁跨越用户代码

## 明确不做

- 不保证崩溃恢复
- 不模拟磁盘页
- 不提供事务
- 不把 key 解释成表名或列名

## 运行

    go test ./stages/stage01/kv
    go test -race ./stages/stage01/kv

下一阶段将把这个抽象替换为 B+Tree，并保留相同的 Store 契约。
