# 教学版架构设计

## 现有设计的问题

旧实现把固定 `node.Row`、Pager、B+Tree、SQL parser、planner 和 HTTP handler 放在一条链路中。这样适合演示结果，不适合学习：

- 无法从最小 KV 实现开始逐步观察数据结构变化。
- SQL 和 HTTP 过早进入核心路径，掩盖存储层语义。
- 旧的分页/B+Tree 边界问题很难用单一测试定位。
- tag 没有稳定的阶段契约，无法复现某个学习节点。

## 新的依赖方向

```text
stage-01 memory KV
        ↓
stage-02 B+Tree
        ↓
stage-03 Pager
        ↓
stage-04 durable KV
        ↓
stage-05 table/schema
        ↓
stage-06 indexes
        ↓
stage-07 transactions
        ↓
stage-08 concurrency
        ↓
stage-09 SQL parser
        ↓
stage-10 query engine
        ↓
stage-11 HTTP adapter
```

依赖只能向下，教学代码不允许反向依赖 HTTP、SQL 或具体业务 Row。

## 每阶段的固定结构

每个阶段都必须提供：

- `README.md`：本阶段问题、设计、限制和运行方式。
- 可独立测试的 Go package。
- 正确性测试和至少一个失败场景。
- 与前一阶段的迁移说明。
- tag 对应的验收记录。

## 接口边界

### KV

```go
type Store interface {
    Get(key []byte) ([]byte, bool)
    Set(key, value []byte) error
    Delete(key []byte) error
    Scan(start, end []byte) Iterator
}
```

### Table

表层负责 Schema 和编码，不直接操作文件偏移；KV 层不认识列名。

### Transaction

事务层定义提交、回滚和冲突语义；查询执行器只依赖事务接口，不直接锁 Pager。

### Adapter

SQL 和 HTTP 都是 adapter。它们可以被替换，不能成为存储层的隐式状态机。

## 正确性优先级

1. 单线程模型正确。
2. 重启和异常恢复正确。
3. 事务边界正确。
4. 并发冲突可解释。
5. 最后才做缓存、批量和吞吐优化。
