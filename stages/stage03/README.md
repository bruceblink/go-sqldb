# Stage 03: Pager

本阶段把固定大小的页映射到文件，并提供最小 PageCache。

目标：固定页大小和页号定位；GetPage 按需读取并缓存；NewPage 分配零页；Dirty 后 Flush 写回并执行 fsync；Close 先刷盘再关闭。

暂不包含 WAL、事务、崩溃恢复、页淘汰和 B+Tree 页编码。