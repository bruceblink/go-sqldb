# Stage 02：内存 B+Tree

本阶段把 Stage 01 的有序 KV 契约替换为一个真正的内存 B+Tree。节点阶数默认很小，方便在测试中观察叶分裂、内部节点分裂、根增长和叶链扫描。

## 当前边界

- key/value 仍然是内存数据，不涉及 Pager、文件、WAL 或恢复；
- 所有 value 只存放在叶节点，内部节点只保存分隔键；
- `Scan` 返回快照，不把内部锁暴露给调用方；
- 删除会移除空叶和收缩单子节点根，但本阶段尚未实现按最小占用率合并；
- `Tree` 实现与 Stage 01 相同的 `Store` 接口。

## 验收

```bash
go test ./stages/stage02/...
go test -race ./stages/stage02/...
```

测试同时使用顺序、逆序、随机写入和 map 模型对照，覆盖根/多层分裂、叶链范围扫描、删除及 buffer 隔离。
