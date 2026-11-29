---
source_sha: 4f806f22ff79978c249600f23ae691a86b426ce3324db37c79d40cbdd8fff118
reviewed: true
---
# 备份和更新 { #backups-and-updates }

两个习惯能让您的服务器保持安全：

- **备份。** 开启数据库的每日备份，并在别处保留一份 `evey-data` 文件夹的副本。
- **更新。** 一条命令就能获取新版本。每当更新要修改数据库时，Evey 都会先自动保存数据库。

本页先讲这两件事，再讲备份里有什么、如何恢复备份，以及如何退回旧版本。

## 定时备份 { #schedule-backups }

1. 打开**管理 → 数据库备份**中的**计划任务**卡片。
2. 在 **Cron 表达式**里设定什么时候运行。`0 3 * * *` 表示每天凌晨 3 点。（格式依次是：分、时、日、月、星期几。）
3. 在**保留天数**里设定每个备份保留多久，例如 `30`。每次定时运行后，更早的备份会被删除。
4. 勾选**启用**，然后点击**保存**。

**立即运行**会马上做一次备份，页面顶部的**创建备份**也一样。

<figure class="evey-shot" markdown="span">
  ![“管理 → 数据库备份”，设置了每日备份](images/admin-backup.webp){ loading=lazy }
  <figcaption>每天凌晨 3 点备份一次，保留 30 天（界面为英文）。</figcaption>
</figure>

备份保存在 `./evey-data/backups` 里。它就在您本来就应该复制到另一块磁盘上的那个文件夹里（见[备份里有什么](#what-a-backup-contains)）。

??? info "通过命令行"

    主机上的脚本或 cron 任务也可以做同样的备份：

    ```bash
    docker exec evey-server evey admin backup
    ```

    它遵循管理面板里的遥测开关（见下文）；`--include-telemetry` 只在这一次运行中包含遥测数据。

无论计划如何，服务器在更新修改数据库之前，也会自动保存数据库（见[更新 Evey](#updating-evey)）。

## 备份里有什么 { #what-a-backup-contains }

备份是**数据库**的副本：账户、个人资料、媒体库及其目录、观看记录和续播位置、合集、播放列表和收藏、设置、插件记录、Webhook、API 密钥、通知和审计日志。

它**不**包含：

- 您的媒体文件；
- 视频缓存（它会自动重新生成）；
- 搜索索引（会根据数据库重建）；
- 片头检测的指纹，保存在 `./evey-data/fingerprints` 里（缺失时会根据媒体文件重新计算）；
- 保存在 `./evey-data` 里的密钥：保护每次登录的 `jwt.key`，`keys` 文件夹（数据库密码、搜索密钥），以及 `hls_aes.key`（加密流媒体分段的密钥，首次启动时创建，权限 0600）；
- 已安装的插件文件。

**所以，也请保留整个 `./evey-data` 文件夹的副本。** 数据库备份可以在同一套安装上恢复 Evey。要从零重建一台机器，您需要这个文件夹。

??? info "遥测数据和文件格式"

    播放和服务器的测量数据（质量图表和负载图表背后的数据）默认不包含在备份里：它们增长最快，而且与您的片库无关。**在备份中包含遥测数据**（**管理 → 服务器配置**）会把它们包含在备份中，适用于手动、定时和命令行备份。恢复备份时，这些表总是会被清空。

    备份是一个 `.tar.gz` 文件，里面有数据库转储，以及一份简短说明，记录校验和（SHA256）和数据库结构版本。

## 机密的静态加密 { #secrets-encrypted-at-rest }

Evey 需要读回的凭据以加密形式保存在数据库中：元数据和字幕的 API 密钥、SMTP
密码、SSO 客户端密钥、推送通知（VAPID）私钥、插件设置中的机密字段、插件局域网
目标的密钥，以及每个 webhook 的签名密钥和自定义请求头的值。账户密码、API 密钥、
会话和重置链接不在此列：数据库只保存它们的哈希。

主密钥是文件 `./evey-data/keys/secrets.key`（容器内为 `/data/keys/secrets.key`，
或 `EVEY_SECRETS_KEY_FILE` 指定的路径）。Evey 在首次启动时创建它，只有服务器可以
读取。它从不写入数据库，因此也从不进入备份，任何插件沙箱都无法读取它。

- **它能防护的：** 单独的数据库转储或备份文件。即使被复制、泄露或在别处恢复，
  其中也没有可用的凭据。
- **它不能防护的：** 能访问这台机器的人，或拥有 `./evey-data` 完整副本（包括其
  `keys` 文件夹）的人，同时拥有数据和密钥。请像保护其中的密码一样保护该文件夹。

### 迁移安装 { #moving-an-installation }

把 `keys/secrets.key` 与备份一起复制（复制整个 `./evey-data` 文件夹即可包含它）。
没有密钥的情况下恢复，数据库可以工作，但每个加密的机密都被视为未设置：管理面板
在每一项上标记 **需重新输入**，仪表盘会列出它们。重新输入的值会用当前的密钥保存；
放回旧的密钥文件则会让它们全部重新可读。

### 密钥文件损坏时 { #when-the-key-file-is-damaged }

存在但无法读取的 `secrets.key` 永远不会被覆盖。服务器照常启动，仪表盘提示密钥
无法读取，在修复该文件之前，每次保存机密都会被拒绝：机密从不以明文保存。文件
缺失时会创建新的密钥，用旧密钥加密的值需要重新输入。

### 更换密钥 { #rotating-the-key }

该文件每行一个密钥，格式为 `id:密钥`（密钥为 base64），第一行用于加密新的机密。
更换时，先停止服务器，添加新的第一行并把旧的一行保留在下面，然后启动：每次启动
时，Evey 都会用第一个密钥重新加密每个机密。当仪表盘不再有需要重新输入的项时，
即可删除旧的一行。

```sh
printf '%s:%s\n' "$(openssl rand -hex 4)" "$(openssl rand -base64 32)"
```

## 恢复备份 { #restore-a-backup }

**管理 → 数据库备份**列出所有备份。可以从列表里选一个恢复，也可以用**从文件恢复**上传一个文件。恢复会替换当前的数据库：那次备份之后的所有内容都会丢失。

!!! warning "只能恢复数据库结构相同的版本所做的备份"
    服务器会先检查文件和数据库结构（结构版本）。如果备份来自数据库结构不同的版本，服务器会拒绝它，而不会加载它。要连同数据一起退回旧版本，见[退回旧版本](#going-back)。

如果服务器已经无法启动，命令行可以恢复更新前保存的安全副本（`pre-migration-*.sql.gz`），但不能恢复这个面板做的 `.tar.gz` 备份：见[恢复](runbooks/recovery.md)。

## 更新 Evey { #updating-evey }

在存放 compose 文件的文件夹里运行：

```bash
docker compose pull && docker compose up -d
docker compose logs -f evey
```

以上就是全部更新步骤。

- **您的数据会先被保存。** 如果新版本需要修改数据库，它会先把副本写到 `./evey-data/backups/pre-migration-*.sql.gz`（保留最近的三份），然后在启动时进行修改。
- 片库很大时，**可能需要几分钟**。容器重新开始应答后，会报告为健康状态。
- **有更新时 Evey 会告诉您。** 它每小时检查一次是否发布了更新的镜像，并在管理面板里提示。它从不自动更新自己。
- **Android 应用会跟上。** 正式版本的镜像带有与它配套的 Android 和 Android TV 应用代码，连接到您服务器的应用会自行取用（[让应用保持最新](getting-started/apps.md#keeping-the-apps-up-to-date)）。
- **正在运行哪个版本：** `docker exec evey-server evey version` 会显示版本号和提交（commit）。

??? info "锁定您运行的确切版本"

    `latest` 跟随最新的正式版本，每次更新都会变。对于您依赖的服务器，请在 `image:` 这一行使用版本标签（`0.1.0`，或只接收其修复的 `0.1`）或固定的 `sha-<commit>` 标签，这样相隔一天的两次拉取运行的是同样的代码。[安装](installation.md#common-variations)中的表格列出了每个标签能给您什么。

### 退回旧版本 { #going-back }

1. 把 compose 文件里 `image:` 这一行改回之前的标签。
2. 如果新版本修改过数据库，请先恢复它在更新前保存的副本：`docker exec evey-server evey admin rollback` 会列出具体步骤和文件路径。
3. 运行 `docker compose up -d`。

片头检测的指纹是唯一不会随您退回的数据。把它们保存在 `./evey-data/fingerprints` 的版本第一次启动时，会把它们从数据库移到那里，并删除已移走的行。旧版本只从数据库读取它们，找不到任何指纹，于是会在片头检测运行时根据媒体文件重新计算：不会丢失任何东西，但服务器会忙一段时间。更新前做的备份仍然包含这些行，恢复该备份即可找回它们。

Android 应用不会随服务器一起回退：它们保留自己运行过的最新应用代码，旧版服务器需要能与之配合。

镜像标签、其他变体和显卡版本的说明见[高级部署](operations/advanced-deployments.md#image-tags-and-variants)。

<!-- sources
contents: internal/app/backup/service.go - BackupTables, CreateBackup (sha256 + schema version in manifest), RestoreBackup (checksum + schema guard), CleanupOldBackups ; internal/adapters/driven/filesystem/backup_store.go
schedule: i18n admin.backup.schedule.* (cronLabel, retentionLabel, runNow) ; admin.backup.createBackup, restoreFromFile ; cmd/evey/main.go (DB cron scheduler, env fallback)
telemetry left out by default, emptied on restore: internal/adapters/driven/postgres/backup.go - DumpAll, telemetryTables ; internal/app/backup/service.go - WithIncludeTelemetry ; internal/adapters/driving/http/settings_handler.go - BackupIncludeTelemetryKey ; i18n admin.serverSettings.backupTelemetry, backupTelemetryHint
command-line backup: cmd/evey/admin_backup.go - adminBackup (--include-telemetry, else the panel setting)
keys outside the dump: internal/config/config.go (EVEY_JWT_PRIVATE_KEY_PATH /data/jwt.key, /data/keys)
pre-migration dump at boot, 3 kept: cmd/evey/database.go - RunMigrations BackupOpts Retention 3 ; internal/adapters/driven/postgres/migrate_backup.go (pre-migration-<stamp>.sql.gz, EVEY_BACKUP_DIR default /data/backups)
update check hourly, never self-updates: internal/app/updatecheck/service.go - checkInterval, firstCheck
app code in the image, apps never go back: Dockerfile (COPY client-updates) ; docs/client-updates.md ; frontend/packages/client/src/native/clientUpdates.test.ts
rollback advisor: cmd/evey/admin_commands.go - adminRollback ; image tags: .github/workflows/ci.yml (sha-<short>, latest gated on vX.Y.Z)
schedule card controls (Enabled, Save, Run now): frontend/apps/web/src/routes/_auth/admin/backup.lazy.tsx ; i18n admin.backup.schedule.enabledLabel, save, cronHelp
-->
