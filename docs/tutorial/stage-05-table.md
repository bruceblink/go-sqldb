# Stage 05：表、Schema 与 Codec

## 1. 学习目标与阶段状态

Stage 04 已经实现 durable KV：以 WAL 记录逻辑 mutation，恢复已提交的数据。Stage 05 在这个基础上引入表模型，把结构化的行映射为 KV key/value。

本阶段已经实现 Schema、独立的行值 Codec、Table CRUD、有序主键编码、历史行键回退以及进程内并发唯一性检查。本教程描述 Stage 05 修订候选的实际实现与验证方法，而不是等待实施的设计。

本文以 [main 提交 `40e0c601a7cd4347088d7b16cdf5b6d0573adf20`](https://github.com/bruceblink/go-sqldb/commit/40e0c601a7cd4347088d7b16cdf5b6d0573adf20) 为核对基准，回应 [PR #22 的教程审查意见](https://github.com/bruceblink/go-sqldb/pull/22#discussion_r4733808813)（2026-11-30，北京时间）。修订候选修复历史整数键别名及 Codec/Schema 边界问题；原始 tag 不代表修订后的实现。修订候选尚未合并或发布。历史兼容边界见第 7 节。

完成本阶段后，应能解释：

- 为什么存储引擎只需要字节序列，而 Table 层需要 Schema 和主键。
- 为什么行值编码与主键编码的目标不同。
- 如何将逻辑主键顺序映射为物理键的字节字典序。
- 如何在已有持久化 KV 上实现 CRUD，以及如何限定兼容性、持久性和并发保证。

本阶段不实现复合主键、二级索引、Table 范围扫描、事务 API、SQL parser、B+Tree 节点序列化或跨进程锁。不提前进入 Stage 06。

## 2. 分层与存储模型

```text
Table API: Open / Schema / Insert / Get / Update / Delete
  ├── Schema 校验与持久化元数据
  ├── primaryValue / rowKey / 历史键回退
  └── codec.Encode / codec.Decode
          ↓
Table.KV: Get / Set / Delete
          ↓
Stage 04 durablekv.Store
  ├── 内存 KV：读取与已提交状态
  └── WAL：Append → Commit → Sync → 更新内存状态
```

Table 只依赖以下 KV 接口：

```go
type KV interface {
    Get([]byte) ([]byte, bool)
    Set([]byte, []byte) error
    Delete([]byte) error
}
```

Schema/Codec 不依赖 KV。Table 不解析 WAL 记录，也没有范围扫描接口。`durablekv.Store` 的持久性来自 Stage 04，而不是 `codec.Encode` 或 Table 的互斥锁。只有实际使用提供相应持久性保证的 KV 实现，才能讨论重启恢复。

以 `users` 表为例，当前 KV 命名空间为：

```text
table/users/schema                         → Schema 元数据字节
table/users/row/v2/027fffffffffffffff       → id=-1 的行值字节
table/users/row/v2/028000000000000000       → id=0 的行值字节
```

新行的物理键由表名、行键格式版本和主键编码组成。行值中仍保留主键列。历史无版本行键另见第 7 节。

## 3. Schema：逻辑约束与持久化元数据

Schema 包含表名、`uint16` Schema 版本、一个主键列名和有序的列定义。列定义包含名称、类型和 `Nullable`。`codec.Value` 包含类型、`Null` 标志以及对应的值字段。

```go
s := codec.Schema{
    Name:       "users",
    Version:    1,
    PrimaryKey: "id",
    Columns: []codec.Column{
        {Name: "id", Type: codec.Int64},
        {Name: "name", Type: codec.String},
        {Name: "note", Type: codec.String, Nullable: true},
    },
}
row := map[string]codec.Value{
    "id":   {Type: codec.Int64, Int64: -1},
    "name": {Type: codec.String, String: "A"},
    "note": {Type: codec.String, Null: true},
}
```

`codec.Schema.Validate` 检查表名非空、版本非零、列数为 1 至 65535、列名非空且不重复、类型合法，以及主键列存在。它没有禁止把主键列声明为 nullable；不过 Table 的 `primary` 和 `primaryValue` 会拒绝缺失、NULL 或类型不匹配的主键。因此应把主键列定义为非 nullable，不要把 Schema 校验误解为全部 Table 约束。

`table.Open` 先复制列定义并校验 Schema，再在共享表锁内读取 `table/<name>/schema`。如果元数据不存在，则写入；如果存在，则对编码后的字节执行 `bytes.Equal`，不一致返回 `table.ErrSchemaMismatch`。

`schemaBytes` 的格式如下，所有长度和整数均为大端：

```text
u32 表名长度 | 表名
u16 Schema 版本
u32 主键列名长度 | 主键列名
按列定义顺序重复：u32 列名长度 | 列名 | u8 类型 | u8 Nullable(0/1)
```

这里没有独立的元数据 magic、列数或 codec 版本字段；不要与行值头部混淆。列名、类型、顺序、nullable 或 Schema 版本的改变都会影响元数据比较。当前没有自动 schema migration 或 ALTER TABLE。`Open` 和 `Schema()` 均复制 `Columns` slice；打开之后修改调用方原始 Schema 或返回的 Schema 不会修改 Table 内部定义。调用方仍不得在 Open 正在读取传入 Schema 时并发修改它。

## 4. 行值 Codec：可解码、确定性、版本检查

### 4.1 字节布局

行值的目标是让同一个 Schema 下的结构化数据能够确定性地编码和解码。它不要求字节排序与逻辑值排序一致。

类型编号由 `codec.Type` 的定义确定：Bool=`01`，Int64=`02`，String=`03`，Bytes=`04`。行值字段的类型由 Schema 决定，不在每个字段前重复写类型编号。

```text
偏移  长度  内容
0     4     magic = 0x54424c31 (ASCII TBL1)
4     1     codec version = 1
5     2     schema version (uint16, big-endian)
7     2     column count (uint16, big-endian)
9     N     null bitmap，N = (column count + 7) / 8
9+N   ...   非 NULL 字段的编码，按 Schema 的 Columns 顺序
```

- Bool：一个字节，false=`00`，true=`01`。
- Int64：`uint64(v.Int64)` 的 8 字节大端表示，**不翻转符号位**。
- String：4 字节无符号大端长度（字节数），再写字符串字节。
- Bytes：4 字节无符号大端长度，再写原始字节。
- NULL：位图第 `i/8` 个字节的第 `i%8` 位设为 1，不写对应字段的 body。非 nullable 列不能为 NULL。空字符串、空 Bytes 与 NULL 不同。

`codec.Encode` 按列顺序查找 map 中的值，不依赖 Go map 的遍历顺序。它要求字段数量与 Schema 一致，字段存在，非 NULL 值的类型匹配。`codec.Decode` 检查头部、版本、列数、长度、null bitmap（包括未使用位）、Bool 取值和输入消费是否完整；Bytes 解码结果会复制数据。读取变长字段时先用无符号宽类型比较长度与剩余输入，再转换为 int，避免 32 位整数溢出。

边界说明：行值头部只含 Schema 版本和列数，不含表名、列名或每列类型。因此必须使用正确的 Schema 解码；仅靠 `Decode` 不能证明两份同版本、同列数 Schema 完全相同。`Encode` 使用标准库 `utf8.ValidString` 拒绝非法 String，`Decode` 使用 `utf8.Valid` 拒绝非法 UTF-8，并检查未使用的 null 位为零。任意二进制数据应使用 Bytes。合法行的字节布局及 codec version 不变；旧实现写入的非法字符串或畸形位图现在返回错误，不自动修改历史数据。

### 4.2 完整行值示例

对第 3 节的 `users` Schema 和 row，`codec.Encode(s, row)` 的结果为 23 字节：

```text
54 42 4c 31     magic TBL1
01              codec version
00 01           schema version = 1
00 03           column count = 3
04              null bitmap：第 2 位为 1（note 为 NULL）
ff ff ff ff ff ff ff ff  id = -1
00 00 00 01 41           name = "A"，1 字节
```

连续十六进制为：

```text
54424c31010001000304ffffffffffffffff0000000141
```

注意：这一行的 value 中 `id=-1` 编码为 `ffffffffffffffff`，但其主键 payload 为 `7fffffffffffffff`。两者不同是有意设计。

## 5. 主键 Codec：row/v2 与顺序保持

### 5.1 当前物理键

`Table.primaryValue` 先确认主键不为 NULL 且类型与主键列匹配，然后写入一个类型字节和相应的 payload。`Table.rowKey` 将这些字节转换为小写十六进制字符串，并加上固定前缀：

```text
primary bytes = type byte || payload
physical key  = table/<name>/row/v2/<hex(primary bytes)>
```

其中 `||` 表示拼接，`hex` 表示 `hex.EncodeToString`，不含空格、`0x` 或分隔符。整个物理键是字节字符串，而不是直接把二进制主键附加到前缀。

对于固定表和固定主键类型，小写十六进制编码保持原始字节的字典序。前缀相同的当前行键因此保持逻辑主键顺序。这个性质不代表不同类型之间存在 SQL 比较语义，也不代表历史 `row/` 和 `row/v2/` 的混合键可以直接全局排序。

### 5.2 Bool：固定宽度编码

Bool 的 payload 分别为 `00` 和 `01`，类型编号为 `01`。

```text
false → 0100
true  → 0101
```

这意味着同一 Bool 主键表最多有两个不同的非 NULL 主键。

### 5.3 Int64：符号位翻转

如果直接把有符号整数转换为 `uint64` 并按大端写入，负数会排在非负数之后。原因是二进制补码的最高位表示符号，而 KV 比较的是无符号字节。

当前 `primaryValue` 使用：

```go
var b [8]byte
binary.BigEndian.PutUint64(b[:], uint64(v.Int64)^(uint64(1)<<63))
```

转换把原始最高位翻转，使负数映射到无符号范围的低半区，非负数映射到高半区。各半区内部保持相对顺序，大端编码使最高有效字节先比较。因此完整 Int64 数值顺序与 payload 字节字典序一致。XOR 是可逆的，固定 8 字节编码不会在当前格式内合并两个不同 Int64 主键。

| Int64 主键 | payload（8 字节） | primary bytes 的 hex |
| --- | --- | --- |
| -9223372036854775808 | `0000000000000000` | `020000000000000000` |
| -1 | `7fffffffffffffff` | `027fffffffffffffff` |
| 0 | `8000000000000000` | `028000000000000000` |
| 1 | `8000000000000001` | `028000000000000001` |
| 9223372036854775807 | `ffffffffffffffff` | `02ffffffffffffffff` |

例如 `users.id=-1` 的完整物理键是 `table/users/row/v2/027fffffffffffffff`。

### 5.4 String / Bytes：有序转义编码

行值的长度前缀有助于解码，但是不能保持字符串字典序。例如 `"aa" < "z"`，而 4 字节长度前缀会让长度为 1 的 `"z"` 先于长度为 2 的 `"aa"`。

当前主键的 `orderedBytes` 使用以下规则：

```text
输入字节为 00：写入 00 ff
输入字节非 00：原样写入
输入结束：追加 00 00
```

`00 ff` 是数据中的零字节转义，`00 00` 是结束标记。两者不会混淆。当一个输入是另一个输入的真前缀时，较短输入的结束标记排在较长输入的后续数据之前。比较首个不同字节时，零字节仍排在非零字节之前，其他字节保持原顺序。编码因此保持字节字典序，并能区分空输入、零字节和不同长度的输入。

下面按输入字节字典序排列。表中 `String` 主键类型前缀为 `03`；若使用相同字节的 Bytes 主键，则把前缀改为 `04`。

| 输入（Go 转义表示） | payload hex | String primary hex |
| --- | --- | --- |
| `""` | `0000` | `030000` |
| `"\x00"` | `00ff0000` | `0300ff0000` |
| `"\x00\x00"` | `00ff00ff0000` | `0300ff00ff0000` |
| `"a"` | `610000` | `03610000` |
| `"a\x00"` | `6100ff0000` | `036100ff0000` |
| `"aa"` | `61610000` | `0361610000` |
| `"z"` | `7a0000` | `037a0000` |
| `"za"` | `7a610000` | `037a610000` |

示例：

```text
table/items/row/v2/0361610000   String("aa")
table/items/row/v2/046100ff0000 Bytes([]byte{'a', 0})
```

这两个示例分别假设 `items` 表的主键列声明为 String 或 Bytes；同一 Schema 不能同时接受这两种类型作为主键。

String 按 Go 字符串的原始字节顺序比较；对于合法 UTF-8 字符串，这是 UTF-8 字节字典序，而不是地区语言排序、大小写折叠或 Unicode 归一化。Bytes 接受任意字节，nil 和空 slice 在主键编码中表示同一个空字节序列；它们不同于 `Value.Null=true`。本阶段没有自定义 collation、复合键或主键解码 API。

## 6. Table CRUD、错误与并发

### 6.1 操作路径

四个 CRUD 都在共享表锁内调用 `resolveRow`。该方法生成当前 v2、历史有序、历史原始三种候选键，去除相同的历史键，读取并解码所有存在的候选，再校验行内主键及物理键归属。它不会因为 v2 命中就忽略历史副本。

- `Insert(row)`：校验主键并解析候选。唯一匹配返回 `ErrDuplicateKey`；无匹配则编码并写入 v2。冲突或解码错误禁止写入。
- `Get(key)`：返回唯一匹配的解码行；没有逻辑匹配返回 `ErrNotFound`。不迁移旧键。
- `Update(key, row)`：确认唯一匹配，再比较 API 参数与新行的主键编码；不一致返回 `ErrPrimaryKey`。完整编码新行并写回原物理键，不是部分更新，也不迁移历史行。
- `Delete(key)`：只删除经验证的唯一匹配物理键。没有匹配返回 `ErrNotFound`；多副本、错位或无法解码的候选禁止删除。

### 6.2 错误边界

| 错误 | 当前含义 |
| --- | --- |
| `table.ErrDuplicateKey` | Insert 找到唯一匹配的逻辑行 |
| `table.ErrNotFound` | Get、Update、Delete 没有找到逻辑匹配的行 |
| `table.ErrRowConflict` | 同一主键存在多个物理副本，或存储的主键与物理键归属不一致 |
| `table.ErrPrimaryKey` | 主键缺失、NULL、类型不符，或 Update 新行主键与 API 参数不同 |
| `table.ErrSchemaMismatch` | Open 的 KV 为 nil，或已保存元数据与传入 Schema 的编码不一致 |
| `codec.ErrSchemaMismatch` | Schema 校验失败，或行值头部的 Schema 版本、列数不匹配 |
| `codec.ErrInvalidValue` | Encode 的行字段数、字段存在性、非 NULL 类型、nullable、UTF-8 或变长字段长度约束不满足 |
| `codec.ErrDecode` | 行值编码不合法，例如 magic/codec 版本错误、截断、非法 Bool、非 nullable 列被标记为 NULL、非法 UTF-8、未使用的 null 位非零、尾随字节 |

Table 还会传递底层 KV 的写入错误和 Codec 的错误。两个包中的 `ErrSchemaMismatch` 是不同的错误值，调用方应检查实际来源，例如使用 `errors.Is(err, table.ErrSchemaMismatch)` 或 `errors.Is(err, codec.ErrSchemaMismatch)`。不要把所有编码错误都归为 Table 错误。

### 6.3 进程内唯一性与持久化

`Table.mu` 是共享的 `*sync.Mutex`。包级 `locks` 使用 `lockIdentity(store, schema.Name)` 查找互斥锁。对于指针类型 KV，标识包含动态类型、指针地址和表名；对于非指针 KV，标识包含类型和表名。因此，多个使用同一个 KV 指针、同一表名的 Table handle 可以串行执行 CRUD，包括 Insert 的检查与写入。

这不是事务隔离，也不是跨进程锁。分别打开同一 WAL 路径而获得不同的 KV 对象、绕过 Table 直接操作 KV、或者使用不同的包装对象，都不在已验证的共享 handle 保证内。`Open` 的元数据检查和首次写入也受同一把锁保护；在同一 KV 对象上并发初始化两个不兼容 Schema 时，只允许一个成功。锁注册表不提供跨进程协调或事务语义。

使用 Stage 04 `durablekv.Store` 时，单次 Set/Delete 按 WAL Append、Commit、Sync、内存更新的顺序执行。当前 Table 的 Open 和 CRUD 不组合为多行事务，也没有跨操作回滚语义。重启后的行状态来自 durable KV 恢复。

## 7. 历史行键兼容：实现、证据与风险

### 7.1 三种格式的历史来源

以下名称仅用于描述历史实现；两种旧格式没有各自独立的版本标识。

| 格式 | 物理键前缀 | Int64 payload | String / Bytes payload |
| --- | --- | --- | --- |
| 最早期无版本格式 | `table/<name>/row/` | 原始大端补码 | u32 大端长度 + 原始字节 |
| 早期有序无版本格式 | `table/<name>/row/` | 符号位翻转 + 大端 | `00 ff` 转义，`00 00` 结束 |
| 当前 v2 | `table/<name>/row/v2/` | 符号位翻转 + 大端 | `00 ff` 转义，`00 00` 结束 |

三种格式均保留一个类型字节，并把编码结果转成小写 hex。Bool 编码在三种格式中相同。历史实现可对照最早的 [CRUD 提交](https://github.com/bruceblink/go-sqldb/blob/01fbc25c8aba3bf62e7351886198eaf689217cd7/stages/stage05/table/table.go) 和 [首次有序编码提交](https://github.com/bruceblink/go-sqldb/blob/5a30d30c8896403c97f7de6a115c72418d283e9e/stages/stage05/table/table.go)，而不是仅根据当前辅助函数推测历史格式。

当前 `legacyOrderedValue` 和 `legacyValue` 分别构造第二种和第一种历史键。`resolveRow` 按 v2、有序历史、原始历史的顺序检查所有不同候选，而不是遇到第一个键就返回。

```text
生成三代候选 → 读取存在的候选 → Decode → 校验行内主键
  ├─ 合法但属于其他主键的历史行：跳过
  ├─ 唯一匹配：返回该行及物理键
  ├─ 无匹配：不存在
  └─ 错位、损坏或多副本：拒绝操作
```

新 Insert 始终写 v2，历史 Update 保留原键，Delete 仅删除唯一匹配。没有全表迁移或自动去重。

### 7.2 已验证的兼容范围

- 原有 `TestLegacyRowRemainsReadableAndUnique` 和 `TestPreviousOrderedStringAndBytesRows` 保留；它们只覆盖使用辅助函数构造的特定历史 fixture。
- `TestThreeRowKeyGenerationsRestartCRUD` 使用独立固定的十六进制键，覆盖 11 种主键样例 × 3 代格式（33 个 durable KV 子测试），检查重启、CRUD、重复插入、新写入 v2 和历史原位更新。
- `TestLegacyIntegerAliasIsolation` 覆盖 4 种整数别名方向；`TestBothLegacyIntegerCandidatesBelongToDifferentRows` 验证两个候选都存在且属于不同主键；冲突、错位和损坏测试验证原始字节不被改写。
- 真实历史升级实验：在 PR #19 合并提交 `28a7f7cac901a5a1837a9d04989c61778ddea09e` 和 PR #20 合并提交 `87c5e1b40bfcfed0658e2b63b303c7168ad17428` 各运行 15 行真实 Table 写入，保留原始 WAL，在副本上用修订候选执行 CRUD、重复检查、别名隔离、更新/删除后重启。Go 1.27.4 下两组通过（30 行）。复现程序见第 9.6 节。

这些是明确的样例与历史提交验证，不是对所有实际旧数据库的无损升级承诺。

### 7.3 已修复缺陷：两种无版本 Int64 格式的别名碰撞

当前 `row/v2/` 与历史 `row/` 分开，解决了新写入与历史写入直接使用同一物理键的问题。但两种旧格式仍共享 `row/` 命名空间。其 Int64 编码只差一个最高位 XOR，导致任何原始编码的整数都存在一个不同的旧有序编码整数，对应相同的物理键。

以 `id=9` 和 `id=math.MinInt64+9=-9223372036854775799` 为例：

```text
最早期编码 Int64(9)：
  02 0000000000000009
早期有序编码 Int64(-9223372036854775799)：
  02 0000000000000009
共同的旧物理键：
  table/users/row/020000000000000009
```

只写入最早期的 `id=9` 历史行时，查询 `math.MinInt64+9` 会生成同一个旧候选键。基准实现只依赖物理键命中；隔离实验已复现误读、错误去重、误更新和误删除。修订候选解码后比较行内主键的当前规范编码，并检查历史键是否为该实际主键的合法候选。不同主键的合法历史行被排除。

| 操作（别名主键） | 基准实现缺陷 | 修订后的语义 |
| --- | --- | --- |
| Get | 返回 `id=9` | `ErrNotFound` |
| Insert | 错误返回 `ErrDuplicateKey` | 可以插入独立 v2 行 |
| Update | 覆盖 `id=9` | `ErrNotFound`，保留旧行 |
| Delete | 删除 `id=9` | `ErrNotFound`，保留旧行 |

若同一逻辑主键同时在多个不同物理键存在，返回 `ErrRowConflict`，不自动选择胜者。若候选无法解码，传递 Codec 错误；若候选主键与物理键不相符，返回冲突错误。所有这些错误都禁止本次操作改写数据。

### 7.4 剩余风险与使用建议

- 两种无版本格式可能在旧版本中已经覆盖或删除数据；本修复不能恢复丢失的信息。旧版本生成的任意非候选物理键无法由点查找发现。
- 重复物理副本只报错，不自动合并；损坏候选会阻止操作，即使另一个候选正常。这是有意的 fail-closed 语义。历史非法 UTF-8 等畸形行也不自动修复。
- 不支持新旧实现同时写入，不支持不同 KV 实例或进程并发打开同一个 WAL；绕过 Table 写入不受共享表锁保护。
- Schema 元数据没有行键格式版本；行值 codec version=1 不是行键版本。当前 `row/v2/` 的顺序保持不能扩展到混合历史物理键的全局排序。
- 性能成本、任意真实历史库的全量迁移和故障数据修复未验证。必须先复制旧 WAL，再进行验证或升级。

## 8. 源码阅读路线

以下链接相对于本教程所在目录。建议按顺序阅读实现，再回到测试确认行为，不要从 README 的完成标记直接推断保证。

1. [`stages/stage05/codec/codec.go`](../../stages/stage05/codec/codec.go)：`Type`、`Column`、`Schema`、`Value`、`Schema.Validate`。理解逻辑约束；再读 `Encode`、`Decode`、`writeBytes`、`readBytes`，画出行值布局。
2. [`stages/stage05/codec/codec_test.go`](../../stages/stage05/codec/codec_test.go)：对照确定性、round-trip、NULL、版本错误和尾随字节测试。检查实际断言，不把潜在边界当成已测试行为。
3. [`stages/stage05/table/table.go`](../../stages/stage05/table/table.go)：先读 `Open`、`schemaBytes` 和 `lockIdentity`；再读 `primary`、`primaryValue`、`orderedBytes`、`rowKey`，手工计算当前键；然后读 `legacyOrderedValue`、`legacyValue` 和 `resolveRow` 的归属校验及冲突处理，再读四个 CRUD。
4. [`stages/stage05/table/table_test.go`](../../stages/stage05/table/table_test.go)：跟踪 CRUD、重启、Schema 版本不匹配、单 handle 并发和键顺序。
5. [`stages/stage05/table/compat_test.go`](../../stages/stage05/table/compat_test.go) 与 [`stages/stage05/table/legacy_ordered_test.go`](../../stages/stage05/table/legacy_ordered_test.go)：检查历史键 fixture 和多 handle 唯一性；再读 [`rowkey_compat_test.go`](../../stages/stage05/table/rowkey_compat_test.go)、[`table_boundary_test.go`](../../stages/stage05/table/table_boundary_test.go) 和 [`codec_boundary_test.go`](../../stages/stage05/codec/codec_boundary_test.go)，理解修订的回归矩阵。
6. [`stages/stage04/durablekv/durable.go`](../../stages/stage04/durablekv/durable.go) 和 [`stages/stage04/wal/wal.go`](../../stages/stage04/wal/wal.go)：向下追踪 Set/Delete 的持久化过程、Replay 与重启边界。

## 9. 测试证据与验证练习

### 9.1 原始测试与新增回归

| 测试 | 实际覆盖 |
| --- | --- |
| `TestRoundTripDeterministic` | 相同行重复编码一致；Int64、中文 String、Bool、Bytes 的 round-trip；修改解码 Bytes 不改变原始行的 Bytes |
| `TestNullableAndErrors` | nullable 行可编码、缺字段、Schema 版本不匹配、尾随字节 |
| `TestCRUDAndRestart` | Insert、重复 Insert、Get、Update、Delete、重复 Delete；关闭并重开 WAL 后确认已删除行不存在 |
| `TestSchemaMismatch` | WAL 重开后用不同 Schema 版本 Open，返回不匹配 |
| `TestConcurrentInsertSingleWinner` | 同一 handle，32 个 goroutine 争用同一主键，1 次成功、31 次重复 |
| `TestSharedStoreHandlesHaveAtomicInsert` | 同一内存 KV 指针和表名的两个 handle，共 32 次并发插入，1 次成功、31 次重复 |
| `TestPrimaryKeyOrder` | 比较 Int64(-1,0,1) 与 String("aa","z","za") 的 `primaryValue` 字节顺序 |
| `TestLegacyRowRemainsReadableAndUnique` | 最早期 Int64(9) 的读取与重复检查 |
| `TestPreviousOrderedStringAndBytesRows` | 早期有序 String/Bytes 的特定 CRUD 与重复检查 |

原有测试覆盖有限。新增 `TestRowKeyOrderBoundaries` 验证完整 v2 物理键的 Bool、Int64 极值、String/Bytes 顺序和零字节；三代重启矩阵验证未删除的更新行恢复。新增 `TestUTF8StringBoundary`、`TestSchemaColumnCountFitsHeader`、`TestMalformedLengthAndUnusedNullBits`、`TestSchemaColumnsAreOwned`、`TestInvalidTextDoesNotPersist` 验证编码及 Schema 边界。`TestSharedHandlesWithLegacyAlias`、`TestDurableSharedHandlesWithLegacyAlias` 和 `TestConcurrentOpenDoesNotReplaceSchema` 验证共享对象内的并发约束。

### 9.2 在指定 Go 工具链上复现现有验收

仓库 `go.mod` 声明 `go 1.27` 和 `toolchain go1.27.4`。在本地可用该版本时，从仓库根目录执行：

```sh
go version
go test ./stages/stage05/... -count=1
go test -race ./stages/stage05/... -count=1
go test ./...
go test -race ./...
go vet ./...
```

定向运行历史兼容和并发唯一性测试：

```sh
go test ./stages/stage05/table -run 'Test(LegacyRowRemainsReadableAndUnique|PreviousOrderedStringAndBytesRows|PrimaryKeyOrder|CRUDAndRestart|SchemaMismatch)$' -v -count=1
go test -race ./stages/stage05/table -run 'Test(ConcurrentInsertSingleWinner|SharedStoreHandlesHaveAtomicInsert)$' -count=20
```

验收证据：基准 [GitHub Actions run 46325879448](https://github.com/bruceblink/go-sqldb/actions/runs/46325879448) 的普通测试和 race 测试通过，但不是修订候选的 CI 结果。修订候选于 2026-11-30 在隔离的真实仓库、Go 1.27.4 Linux AMD64 上执行整仓 `go test -count=1 ./...`、`go test -race -count=1 ./...`、`go vet ./...`，均通过；Stage 05 普通测试重复 10 次、race 测试重复 20 次、`GOARCH=386 go test ./stages/stage05/codec -count=1` 均通过。两份真实历史 WAL 升级验证通过。CI 配置补充 `go vet ./...`；修订候选尚未推送，因此仍需合并前后的远程 CI 验收。

### 9.3 练习 A：手工推导并检验排序

在纸上计算 `math.MinInt64`、-1、0、1、`math.MaxInt64` 的 8 字节 payload。比较旧原始编码与当前编码。解释为什么 XOR 和大端表示需要同时成立。

在 `table` 包的临时测试文件中，用 `bytes.Compare` 检查 `primaryValue` 和 `rowKey`（将 `Table.prefix` 设为 `table/users`）。对 String 和 Bytes 分别使用空输入、单个 NUL、连续 NUL、`a`、`a\x00`、`aa`、`z`、`za`；Bytes 额外测试 `0xff`。断言所有相邻逻辑主键的完整物理键严格递增，同一类型的不同逻辑键不相等。注意 nil/空 Bytes 逻辑等价，不应断言二者不同。

再把第 4.2 节的 row 送入 `codec.Encode`，用 `hex.EncodeToString` 对比预期十六进制，调用 `codec.Decode` 验证 -1、`"A"` 和 NULL。修改一个字节或追加尾随字节，明确该修改对应哪条解码约束。不要假设任意字节翻转一定可被检测；行值没有自己的 CRC。

### 9.4 练习 B：验证未删除的行跨重启恢复

参照 `TestCRUDAndRestart`，使用 `t.TempDir()` 创建全新 WAL 文件。插入两个不同主键；更新第一行，删除第二行，关闭并重新打开 durable KV 与 Table。断言第一行保留更新值，第二行返回 `ErrNotFound`，第一行再次 Insert 返回 `ErrDuplicateKey`。记录测试运行结果。这个练习补充现有测试只检查删除后重启的覆盖缺口。

### 9.5 练习 C：历史整数别名回归测试（修订后应通过）

不要在有价值的历史 WAL 上进行本练习。以下为独立 fixture 的示例，可临时放在 `stages/stage05/table/` 下的 `_test.go` 文件中。它复用现有测试的 `users()`、`user()` 和 `newMemoryKV()`，不依赖当前历史键编码辅助函数构造 fixture。

```go
package table

import (
    "errors"
    "math"
    "testing"

    "github.com/bruceblink/go-sqldb/stages/stage05/codec"
)

func TestExerciseLegacyIntAlias(t *testing.T) {
    store := newMemoryKV()
    tab, err := Open(store, users())
    if err != nil {
        t.Fatal(err)
    }
    original := user(9, "legacy")
    raw, err := codec.Encode(users(), original)
    if err != nil {
        t.Fatal(err)
    }
    // 历史最早期格式的固定物理键，而不是 current helper。
    oldKey := []byte("table/users/row/020000000000000009")
    if err := store.Set(oldKey, raw); err != nil {
        t.Fatal(err)
    }
    alias := codec.Value{Type: codec.Int64, Int64: math.MinInt64 + 9}
    got, err := tab.Get(alias)
    if !errors.Is(err, ErrNotFound) {
        t.Fatalf("want ErrNotFound for absent logical key; got=%+v err=%v", got, err)
    }
}
```

```sh
go test ./stages/stage05/table -run '^TestExerciseLegacyIntAlias$' -count=1 -v
```

正确的逻辑语义是未命中。基准实现会返回 `id=9`；修订候选应通过此测试。也可直接运行 `TestLegacyIntegerAliasIsolation`，它在真实 durable KV 中验证所有 CRUD 和重启。练习完成后删除临时测试文件。

### 9.6 练习 D：用真实历史版本生成 WAL

以下命令在修订候选的仓库根目录执行。只操作新建临时目录中的测试数据；绝不使用实际业务 WAL。`testdata` 下的程序不参与常规 package 构建。两个历史工作树分别编译历史 Table，而不是使用新版辅助函数伪造旧数据。

```sh
set -eu
export GOTOOLCHAIN=go1.27.4
root=$(pwd)
helper="$root/stages/stage05/testdata/history_check.go"
work=$(mktemp -d)
for item in \
  19:28a7f7cac901a5a1837a9d04989c61778ddea09e \
  20:87c5e1b40bfcfed0658e2b63b303c7168ad17428; do
  n=${item%%:*}; sha=${item#*:}
  git worktree add --detach "$work/pr$n" "$sha"
  (cd "$work/pr$n"; go run "$helper" generate "$work/pr$n-original.wal")
  cp "$work/pr$n-original.wal" "$work/pr$n-upgrade.wal"
  (cd "$root"; go run "$helper" verify "$work/pr$n-upgrade.wal")
  git worktree remove "$work/pr$n"
done
# 保留 work 下的原始 WAL 和升级副本供检查，确认后自行清理。
```

每个版本预期生成 15 行，验证读取、重复主键、更新、重启、删除、再次重启，以及历史整数别名的独立 v2 写入。隔离环境的实际两组验证已通过。

## 10. 阶段出口与后续边界

参照 [Stage 05 README](../../stages/stage05/README.md) 和 [仓库开发计划](DEVELOPMENT_PLAN.md)，验收命令为 `go test ./...`、`go test -race ./...`、`go vet ./...`。原始阶段标签曾指向 `40e0c601a7cd4347088d7b16cdf5b6d0573adf20`。因历史行键兼容性缺陷，维护者明确批准一次性替换 `stage-05-table`：独立修复 PR 经远程 CI、审查、合并及主线验收后，删除旧标签并从验收通过的合并提交重新创建同名标签。原始提交 SHA 保留作为历史教学参考；其他阶段标签仍遵守不可变规则。

本阶段已实现有序主键编码，而不是范围查询。后续 Stage 06 讨论二级索引及范围扫描。本修订不进入 Stage 06，不改变历史有效行的编码，不引入事务或跨进程锁。
