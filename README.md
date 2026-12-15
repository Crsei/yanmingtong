# 研明通

Go API 与后台任务、PostgreSQL、MinIO、React 工作区、OpenAPI 契约及生成的 TypeScript 客户端。运行环境：Docker Engine + Compose v2。直接开发使用 Go 1.26.11、Node 24.23.0 和 pnpm 11.9.0。

- [下载九份分岗 Excel 模板](docs/数据收集/研明通-分岗填报包.zip)
- [公司数据整理指南](docs/数据收集/公司数据整理指南.md)
- [批量导入：本机预检、确认、查账和开通账号](docs/数据收集/批量导入操作说明.md)
- [试运行操作手册：各岗位办理、批量派师、Excel 导出、账号与规则、更正和日志](docs/试运行操作手册.md)

## 本机启动全角色工作区

仅首次部署时，在仓库根目录创建本机环境文件。已有数据卷须继续使用配套密钥，**不要覆盖原文件**。不要在生产使用本机预览配置。

```bash
(umask 077; set -C; printf 'YMT_DB_PASSWORD=%s\nYMT_S3_USER=ymtlocal\nYMT_S3_PASSWORD=%s\n' "$(openssl rand -hex 24)" "$(openssl rand -hex 32)" >infra/.env)
docker compose --env-file infra/.env -f infra/compose.yaml --profile local-http up -d --build http-web worker
```

打开 `http://localhost:8080/login`。新库没有默认账号。可从本机管理工作台导入已核准的 01 组织与账号，或建立部门并开通员工。新账号和重置后的账号用独立临时密码登录，首次登录必须改密。系统管理仅按需启动，与业务登录和只读预览隔离。

## 开发和验证

```bash
pnpm install --frozen-lockfile
pnpm build:web:workspace
bash apps/web/scripts/test-live.sh portal pilot
bash backend/integration/test-backend.sh pilot
```

导入验收使用临时容器、真实空白模板和合成数据。部署时升级配套的 API、worker 和数据库迁移。生产需独立配置 HTTPS、密钥和最小访问权限。勿将账号文件、真实工作簿、合同、凭证或备份放入源代码仓库。
