# Stage 03：固定页与 PageCache

Stage 02 的 B+Tree 仍然只存在于内存。本阶段只引入一个概念：把固定大小的页映射到文件。

关键不变量：
1. 文件大小必须是 PageSize 的整数倍，否则打开失败。
2. 合法页号范围是 [0, PageCount)，超出范围返回 ErrInvalidPage。
3. 新页全零并立即进入 dirty 状态。
4. 修改已加载页后必须显式调用 Dirty，刷盘只写 dirty 页。
5. Flush 完成写入后调用 Sync，但这不是事务提交协议。

运行：go test ./stages/stage03/pager；go test -race ./stages/stage03/pager

当前 cache 永不淘汰，适合学习页布局和文件偏移。下一阶段才讨论 WAL、提交边界和恢复。