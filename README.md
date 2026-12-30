# 研明通

Go API 与后台任务、PostgreSQL、MinIO、React 工作区、OpenAPI 契约及生成的 TypeScript 客户端。运行环境：Docker Engine + Compose v2。直接开发使用 Go 1.26.11、Node 24.23.0 和 pnpm 11.9.0。

- 超级管理员「系统管理」或负责人「部门管理」→ 批量导入：[Excel 空白模板](apps/web/public/templates/manager-import.xlsx) · [脱敏示例](apps/web/public/templates/manager-example.xlsx) · [含图示例包](apps/web/public/templates/manager-pictures.zip) · [填表与导入说明](docs/数据收集/批量导入操作说明.md#网页导入)
- 超级管理员「系统管理 → 批量导入 → 合同与收款」：[历史合同与收款模板](apps/web/public/templates/manager-contracts.xlsx) · [匹配已有学生、销售和来源](docs/数据收集/批量导入操作说明.md#批量补录已签合同和收款)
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

## 在空库开通超级管理员

已部署但还没有账号的机器：先 `git pull --ff-only`，保留原 `infra/.env` 和数据卷，重新执行上面的 `docker compose … up -d --build http-web worker`。账号、部门、岗位都保存在数据库中，**不复制演示用的 `.env.accounts`**。本机浏览器打开 `http://localhost:8080/login`，空库才显示「初始化系统」。

1. 在部署机器的项目根目录、交互式终端中执行以下命令（不要加 `-T`，不要重定向输出）：

   ```bash
   docker compose --env-file infra/.env -f infra/compose.yaml --profile local-http exec http-api /app/account bootstrap
   ```

   使用 HTTPS 服务时改用 `docker compose --env-file infra/.env -f infra/compose.yaml exec api /app/account bootstrap`，访问已部署的 HTTPS 登录页。初始化码有效 15 分钟，重新执行会使旧码失效。不要把码放进网址、环境文件、聊天或日志。

2. 点「初始化系统」，输入初始化码、管理员姓名、登录账号、首个部门编码与名称、独立临时密码。部门编码须与后续表格一致。先初始化，再导入组织数据。没有通用账号或密码。
3. 成功后用临时密码登录，修改为本人密码并重新登录。进入「系统管理」→「员工与权限」→「新增员工」，在「所属部门」旁可直接新建部门。录好员工后到「学生与授课」建档、派师和登记课时，不用切换账号。详见[管理员直接录入](docs/试运行操作手册.md#管理员直接录入)。
4. 员工可以用唯一姓名和密码登录，重名请使用个人工号、手机号或邮箱。学管在本人负责的学生详情中可以开通学生账号和重置临时密码；「学生建档」「新增派师」另行授权。详见[从学管建档到财务复核](docs/试运行操作手册.md#从学管建档到财务复核)。
5. 部门负责人从工作台菜单进入「部门管理」，管理本部门人员、学生、授课、规则和批量导入。可用「部门岗位预览」查看本部门各岗位，不继承跨部门或财务独立复核权限。请在升级前核对已授权的负责人名单。

已有超级管理员的机器只需正常升级，**不需要重做初始化或配置演示账号**。登录后点「系统管理」→「全局工作台」，选择部门，按角色、姓名或页面名称搜索并打开。未建员工的部门也可以看岗位页面；个人记录需选择具体身份。预览时顶部可「切换预览」或「返回系统管理」，无需重新登录。详见[全局工作台说明](docs/试运行操作手册.md#全局工作台)。

初始化成功后入口永久关闭。已有部门、账号或岗位的数据库也不能初始化，升级不会把负责人或只读预览账号转成超级管理员。此类环境继续使用[本机管理工作台](docs/数据收集/批量导入操作说明.md#打开工作台)，不要为启用入口而清库。

## 销售签单与教务交接

1. 在「系统管理」或「部门管理」的「员工与权限」中，为本部门三位负责人开通教务岗位。进入「部门与专业 → 设置教务负责人」，为设计、理工、文科各选一人。首次保存会复用同名专业，缺少的专业会自动创建。
2. 启用前核对历史服务计划的专业。配置生效后，教务只可访问所负责专业的学生及交付，未归类或属于其他专业的旧记录不会自动划入这三类。系统不会根据院校专业的自由文本推断服务专业。
3. 销售在「客户跟进」新建客户或改状态，选择「已签单」后继续确认合同。也可从「签单管理」进入。填写班型、专业、合同原件、收款凭证和分期，逐类填写服务名称与交付时间。已收和待收合计须等于合同金额。
4. 确认签单后，对应教务在「入学规划 → 交接详情」按交付项选择教师。候选教师须有匹配的专业范围和授课资格，自定义类目使用「其他」资格。学管由教务后续安排。
5. 原签约销售和当前负责人可维护客户资料。已签约合同保留原签约人与金额。销售在「客户详情 → 合同收款」保存草稿或提交审核，财务在「收款交接详情」核对并登记实际到账。销售填报不会直接生成财务流水。

## 开发和验证

```bash
pnpm install --frozen-lockfile
pnpm build:web:workspace
bash apps/web/scripts/test-live.sh admin
bash apps/web/scripts/test-live.sh portal pilot
bash backend/integration/test-backend.sh pilot
```

导入验收使用临时容器、真实空白模板和合成数据。部署时升级配套的 API、worker 和数据库迁移。生产需独立配置 HTTPS、密钥和最小访问权限。勿将账号文件、真实工作簿、合同、凭证或备份放入源代码仓库。
