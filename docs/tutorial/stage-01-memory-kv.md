# Stage 01：内存 KV 验收

这是新的教学主线第一个实现阶段。它故意不复用旧的 page.Table，让 key/value、复制语义和 range scan 先被单独验证。

验收标准：

- CRUD 正确；
- 扫描结果按字节序排列；
- [start, end) 边界正确；
- 调用方修改输入/输出不会污染存储；
- 普通测试和 race 测试通过。
