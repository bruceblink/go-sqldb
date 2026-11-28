# go-sqldb

一个从零实现数据库的 Go 教学项目。

主线从内存 KV 开始，逐步实现 B+Tree、Pager、持久化恢复、表与索引、事务、并发控制、SQL、CLI 和 HTTP 适配。每个阶段都以独立测试和不可变 tag 作为学习快照。

## 当前阶段

当前从全新仓库历史开始，第一阶段是内存 KV：

```bash
go test ./...
go test -race ./...
```

详细路线见 [docs/tutorial/DEVELOPMENT_PLAN.md](docs/tutorial/DEVELOPMENT_PLAN.md)。

## 学习方式

```bash
git checkout stage-01-memory-kv
go test ./...
go test -race ./...
```

本项目优先教学清晰度和可验证性，不追求生产数据库功能。
