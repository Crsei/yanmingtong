// Run explicitly on the local HTTP preview only. Neither Vite nor Compose
// loads this file. Provision through the audited operator CLI, never an API.
import { spawnSync } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { constants, closeSync, fstatSync, fsyncSync, openSync, readFileSync, writeSync } from 'node:fs';
import { parseEnv } from 'node:util';

const container = process.argv[2] ?? 'yanmingtong-b0-http-api-1';
function docker(args, input) {
  const result = spawnSync('docker', args, { encoding: 'utf8', input, stdio: ['pipe', 'pipe', 'inherit'] });
  if (result.status !== 0) throw new Error('本地演示配置失败，请核对 http-api、数据库容器及迁移版本。');
  return result.stdout.trim();
}
const [service, project] = docker(['inspect', '--format',
  '{{index .Config.Labels "com.docker.compose.service"}} {{index .Config.Labels "com.docker.compose.project"}}', container]).split(' ');
if (service !== 'http-api' || !project) throw new Error('请指定本地预览的 http-api 容器。');
const db = docker(['ps', '-q', '--filter', `label=com.docker.compose.project=${project}`, '--filter', 'label=com.docker.compose.service=db']);
if (!/^[0-9a-f]+$/.test(db)) throw new Error('本地预览应恰好有一个运行中的数据库容器。');
const sql = query => docker(['exec', '-i', db, 'psql', '-XqAt', '-v', 'ON_ERROR_STOP=1', '-U', 'ymt', '-d', 'ymt'], query);
if (sql("SELECT to_regclass('preview_grants') IS NOT NULL AND NOT EXISTS (SELECT FROM departments WHERE code NOT IN ('PREVIEW','PREVIEW-SECOND'));") !== 't') {
  throw new Error('仅允许在已迁移的独立本机演示库开通预览。');
}

const roles = [
  ['director', '部门负责人'], ['academic', '教务'], ['finance', '财务'],
  ['advisor', '学管'], ['teacher', '课任老师'], ['sales', '销售'], ['blogger', '博主'],
  ['student', '学生'], ['editor', '内容审核'], ['guest', '游客'],
];
const accounts = [
  // The console login has no staff role. Explicit preview grants are separate
  // from the normal guest binding and never applied to a department director.
  ['ADMIN', 'PREVIEW', 'guest', '全局预览管理员'],
  ...roles.map(([role, name]) => [role.toUpperCase(), 'PREVIEW', role, `演示${name}`]),
  ...roles.map(([role, name]) => [`SECOND_${role.toUpperCase()}`, 'PREVIEW-SECOND', role, `二部演示${name}`]),
];
const file = new URL('.env.accounts', import.meta.url);
const fd = openSync(file, constants.O_CREAT | constants.O_APPEND | constants.O_RDWR | constants.O_NOFOLLOW, 0o600);
function append(text) {
  writeSync(fd, text);
  fsyncSync(fd);
}
try {
  const stat = fstatSync(fd);
  if (!stat.isFile() || stat.nlink !== 1 || stat.uid !== process.getuid() || (stat.mode & 0o077)) {
    throw new Error('infra/.env.accounts 必须是本人持有、仅本人可读写的独立文件（0600）。');
  }
  // Keep each successful account if provisioning is interrupted. Never execute
  // dotenv as shell code, reset accounts, or pass a password in Docker arguments.
  const saved = parseEnv(readFileSync(fd, 'utf8'));
  if (!stat.size) append('# 仅供本机演示，禁止提交、转发或用于生产。修改本文件不会重置数据库密码。\nYMT_LOGIN_URL=http://localhost:8080/login\nYMT_DEPARTMENT=PREVIEW\n');
  else if (saved.YMT_DEPARTMENT !== 'PREVIEW') throw new Error('现有文件不是本地演示账号清单，不会覆盖。');
  const rows = [];
  for (const [slot, department, role, name] of accounts) {
    const key = `YMT_${slot}`;
    let id = saved[`${key}_ID`];
    if (!id || !saved[`${key}_PASSWORD`]) {
      if (`${key}_ID` in saved || `${key}_PASSWORD` in saved) throw new Error(`${name}的已有记录不完整，请先核对。`);
      id = `YMT-${slot}-${randomBytes(3).toString('hex').toUpperCase()}`;
      const password = randomBytes(18).toString('base64url');
      const title = department === 'PREVIEW' ? '本地预览部门' : '升学规划二部';
      docker(['exec', '-i', container, '/app/account', 'provision', '--fixture',
        '--department', department, '--department-name', title, '--major-code', 'PREVIEW-STUDY', '--role', role,
        '--identifier', id, '--display-name', name, '--reason', '本地预览分角色验收'], `${password}\n`);
      append(`\n# ${name}\n${key}_ID=${id}\n${key}_PASSWORD=${password}\n`);
    }
    if (!new RegExp(`^YMT-${slot}-[A-F0-9]{6}$`).test(id)) throw new Error(`${name}不是本机生成的演示标识。`);
    rows.push(`('${slot}', '${id}', '${department}', '${role}', '${name}')`);
  }
  // Resolve exactly the generated accounts, not every employee of either department.
  sql(`BEGIN;
    CREATE TEMP TABLE roster (slot text PRIMARY KEY, binding_id uuid UNIQUE NOT NULL) ON COMMIT DROP;
    INSERT INTO roster
    SELECT r.slot, b.id FROM (VALUES ${rows.join(',')}) r(slot, identifier, department, role, name)
    JOIN login_identifiers i ON i.namespace='employee' AND i.normalized=r.identifier
    JOIN users u ON u.id=i.user_id AND u.display_name=r.name AND u.disabled_at IS NULL
    JOIN departments d ON d.code=r.department
    JOIN role_bindings b ON b.user_id=u.id AND b.department_id=d.id AND b.role=r.role
    JOIN majors m ON m.id=b.major_id AND m.code='PREVIEW-STUDY'
    WHERE b.valid_from <= now() AND (b.valid_until IS NULL OR b.valid_until > now());
    DO $$ BEGIN
      IF (SELECT count(*) FROM roster) <> ${accounts.length} THEN
        RAISE EXCEPTION '演示清单与授权不一致，未开通预览';
      END IF;
    END $$;
    WITH granted AS (
      INSERT INTO preview_grants(admin_binding_id,target_binding_id)
      SELECT a.binding_id,t.binding_id FROM roster a CROSS JOIN roster t WHERE a.slot='ADMIN' AND t.slot <> 'ADMIN'
      ON CONFLICT DO NOTHING RETURNING admin_binding_id,target_binding_id
    )
    INSERT INTO audit_log(action,object_type,object_id,reason,version)
      SELECT 'preview.grant','role_binding',target_binding_id::text,'本机只读授权：'||admin_binding_id,1 FROM granted;
    COMMIT;`);
  console.log('本地登录清单：infra/.env.accounts（已有账号不会重置）');
} finally {
  closeSync(fd);
}
