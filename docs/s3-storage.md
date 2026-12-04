# S3 文件存储

Octopus 默认使用本地文件仓库。将以下字段合并到 `data/config.json`，重启后即可使用 S3。Bucket 需预先创建。

```json
{
  "relay_body_storage": {
    "backend": "s3",
    "enabled": true,
    "capture_media": true,
    "s3": {
      "bucket": "octopus-data",
      "prefix": "octopus",
      "region": "us-east-1",
      "endpoint": "http://127.0.0.1:9000",
      "path_style": true
    }
  }
}
```

`endpoint` 是 RustFS 等兼容服务的 S3 API 地址。在容器内部署时使用 Octopus 容器可访问的服务地址。AWS S3 可以省略 `endpoint` 和 `path_style`。S3 凭据走 AWS SDK 默认凭据链，可用 `AWS_ACCESS_KEY_ID`、`AWS_SECRET_ACCESS_KEY`、可选的 `AWS_SESSION_TOKEN` 或部署角色。应用需要列出所用前缀以及读取、写入、删除对象和中止分片上传的权限。

也可通过环境变量配置 `OCTOPUS_RELAY_BODY_STORAGE_BACKEND`、`OCTOPUS_RELAY_BODY_STORAGE_S3_BUCKET`、`OCTOPUS_RELAY_BODY_STORAGE_S3_PREFIX`、`OCTOPUS_RELAY_BODY_STORAGE_S3_REGION`、`OCTOPUS_RELAY_BODY_STORAGE_S3_ENDPOINT`、`OCTOPUS_RELAY_BODY_STORAGE_S3_PATH_STYLE` 和 `OCTOPUS_RELAY_BODY_STORAGE_CAPTURE_MEDIA`。媒体原文默认关闭。也可在「设置 → 日志设置」更改「采集媒体原文」，保存后以后台设置为准，对新请求和连接生效。

| 桶内子目录 | 内容 |
|---|---|
| `relay-bodies/` | 大文本和已启用采集的媒体原文。管理员仍从日志页面下载完整原文，小正文和摘要仍保存在数据库。 |
| `staging/` | 图片编辑、音频转写的 multipart 附件及上传的备份 ZIP。处理完成后清理，后台回收超过 24 小时的残留暂存。 |
| `backups/` | 管理员主动写入的持久 ZIP 备份，保留周期由桶策略配置。 |

后台回收会保留仍被日志引用的对象。新上传的孤立日志对象有 24 小时宽限，便于等待日志落库。可以给桶配置中止未完成分片的生命周期规则，覆盖进程意外退出的情况。独立的 Octopus 部署各使用独立前缀。

## 迁移本地原文

1. 正常停止旧实例，让待保存的日志写入数据库。
2. 使用指向同一个数据库的 S3 配置，并保留 `relay_body_storage.directory` 指向旧正文目录。
3. 运行 `octopus --config /path/to/config.json storage migrate-relay-bodies`。命令按日志引用复制，逐个核对原文大小和 SHA-256，支持重复运行。旧文件会保留。
4. 确认命令成功，再用同一份配置启动 Octopus。选一条历史日志和一条新日志，通过原有下载按钮核对结果。

## 备份和恢复

- 现有设置页可像以前一样下载和上传 ZIP。启用 S3 时，导出从桶读取日志原文，上传的 ZIP 使用桶暂存并以 Range 请求读取。
- 使用管理员令牌请求 `POST /api/v1/setting/export/s3?include_logs=true&include_stats=true`，可将 ZIP 持久化到桶。响应的 `data.key` 是相对于配置前缀的键。包含日志时，ZIP 同时纳入所引用的原文。
- 使用管理员令牌请求 `POST /api/v1/setting/import?s3_key=<URL 编码的 data.key>`，可直接从桶恢复。ZIP 恢复沿用现有的增量导入规则。

## 免挂载本地持久卷

将 `OCTOPUS_DATABASE_TYPE` 设为 `postgres` 或 `mysql`，通过 `OCTOPUS_DATABASE_PATH` 注入该数据库的 DSN。配置可由环境变量或只读配置文件提供。已有 SQLite 数据可通过逻辑备份迁到目标数据库。迁往 PostgreSQL 的操作见 [PostgreSQL 迁移指南](postgres-migration.md)。容器部署可通过替换镜像升级。

## 接入测试

对独立测试桶设置 `OCTOPUS_TEST_S3_ENDPOINT`、`OCTOPUS_TEST_S3_BUCKET` 和 AWS SDK 凭据，然后运行以下命令。

```sh
go test ./internal/server/handlers -run '^TestS3' -count=1
```

测试使用各自的随机前缀并清理测试对象，覆盖 9 MiB multipart、原文鉴权下载、历史迁移、备份和恢复。
