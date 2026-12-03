# 从 SQLite 迁移到 PostgreSQL

新版 Octopus 启动时会自动创建或更新 PostgreSQL 表结构。升级已有 PostgreSQL 库时，迁移 009 会把总计、每日、每小时、模型、渠道、API Key 六组统计的 `input_cost` 和 `output_cost` 从 `real` 扩为 `double precision`。已有 PostgreSQL 数值按原值扩位。以前在单精度中舍入的低位需要从原始统计数据恢复。

## 切换步骤

1. 暂停新请求并正常停止 SQLite 实例，让内存中的统计、渠道用量和待保存日志落库。保留数据库和正文目录。需要通过管理页导出时，可以从一致的 SQLite 副本和正文副本启动临时实例，使用此次迁移的新版程序完成导出。
2. 在设置页导出备份，勾选包含统计、包含日志、包含日志完整正文。ZIP 同时包含数据库记录和外置正文。使用新版导出会纳入 API Key 已消耗的每日媒体计数。
3. 为目标实例创建空的 PostgreSQL 数据库，配置 `OCTOPUS_DATABASE_TYPE=postgres` 和 `OCTOPUS_DATABASE_PATH` 后启动。给目标实例单独的正文目录，或单独的 S3 前缀。这样目标启动时的孤立文件清理只扫描它自己的仓库。
4. 在目标实例的设置页导入 ZIP。导入保留原记录 ID、禁用状态、协议覆盖和授权关系，并推进 PostgreSQL 的自增序列。管理员账号由目标实例初始化，使用目标账号登录并按需设置密码。
5. 比对渠道、API Key、日志条数和费用，抽查一条历史原文能完整下载，再把请求入口切到目标实例。切换前保留旧实例的数据和配置，便于回到 SQLite。

使用 S3 前缀和凭据的配置见 [S3 文件存储](s3-storage.md)。

## 最近的数据库变更

| 变更 | 升级与迁入行为 |
|---|---|
| 渠道授权和模型协议覆盖 | 启动自动建立 `channel_grants`、新增授权和模型协议字段。迁移 008 移除旧唯一索引。历史分组条目按原渠道和模型选 Key，已有显式授权随备份还原。 |
| 生图、语音和 Realtime | 启动自动新增 API Key 媒体日限额及计数表。新版备份携带限额和已消耗计数。 |
| 媒体摘要和完整正文 | 启动自动新增日志字段。ZIP 携带已归档的原文和引用，过去只保存的摘要仍可查看。 |
| S3 与管理页 | S3 后端由运行配置指定。管理页根据实际数据库类型决定是否显示 SQLite 状态。 |

## 演练命令

提供本地 PostgreSQL 测试库的 URL 格式 DSN，并设置 `OCTOPUS_TEST_POSTGRES_DSN`，再运行以下命令。测试创建独立 Schema，覆盖旧表升级、SQLite ZIP 恢复、大批量日志、自增 ID、禁用状态和费用精度。

```sh
go test ./internal/op -run '^TestPostgresUpgradeAndRestoreSQLiteArchive$' -count=1 -v
```
