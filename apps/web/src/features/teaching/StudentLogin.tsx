import { useState, type FormEvent } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { QueryState } from '../../ui/Business';
import styles from './StudentLogin.module.css';

const path = '/advising/students/{id}/login';

export default function StudentLogin({ id }: { id: string }) {
  const { api, session } = useWorkspace();
  const client = useQueryClient();
  const preview = !!(session.systemPreview || session.previewAdminBindingId);
  const params = { path: { id } };
  const queryKey = ['portal', 'student-login', id];
  const query = useQuery({ queryKey, enabled: !preview,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET(path, { params, signal, cache: 'no-store' })) });
  const [editing, setEditing] = useState<string>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [receipt, setReceipt] = useState('');
  if (preview) return null;

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const login = query.data;
    if (!login || !editing || login.version !== editing || busy) return;
    const form = new FormData(event.currentTarget);
    const password = String(form.get('password'));
    if (password !== form.get('confirm')) {
      setError('两次输入的临时密码不一致。');
      return;
    }
    if (Array.from(password).length < 12 || new TextEncoder().encode(password).length > 1024) {
      setError('临时密码至少 12 个字符，且不超过 1024 字节。');
      return;
    }
    const create = login.status === 'unbound';
    setBusy(true); setError('');
    try {
      // Submit directly: the temporary password must not enter the query cache.
      const saved = dataOrThrow(await api.PUT(path, { params, body: {
        action: create ? 'create' : 'reset', version: editing, password,
        identifier: create ? String(form.get('identifier')).trim() : undefined,
      } }));
      await client.cancelQueries({ queryKey });
      client.setQueryData(queryKey, saved);
      setEditing(undefined);
      setReceipt(create ? '学生账号已开通。' : '临时密码已重置。');
    } catch (cause) {
      if (cause instanceof ApiFailure && (cause.status === 422 || cause.problem.code === 'conflict')) {
        setError(explain(cause));
      } else {
        setEditing(undefined);
        setError(cause instanceof ApiFailure ? explain(cause) : '暂时无法确认操作结果，请核对账号状态后再办理。');
        await query.refetch();
      }
    } finally { setBusy(false); }
  }

  return <section className={`panel ${styles.login}`} aria-label="学生登录账号">
    <QueryState query={query}>{login => {
      const create = login.status === 'unbound';
      const open = !!editing && editing === login.version;
      const action = create ? '开通学生账号' : '重置临时密码';
      return <>
        <div className={styles.header}>
          <h3>学生登录账号</h3>
          {login.status === 'restricted' ? <span>已绑定，需联系管理员核对身份</span> : <>
            <span>{create ? '未开通' : <>已开通 · <strong>{login.identifier}</strong></>}</span>
            {!open && <button className="button outline" type="button" disabled={busy} onClick={() => {
              setEditing(login.version); setReceipt(''); setError('');
            }}>{action}</button>}
          </>}
        </div>
        {receipt && <p role="status">{receipt}请将账号和临时密码单独告知学生本人，首次登录后须修改密码。</p>}
        {editing && !open && !busy && <p role="alert">账号或档案已变更，请重新核对。</p>}
        {open && <form aria-label={action} autoComplete="off" onSubmit={submit}>
          <p className="biz-note">{create ? '仅为该生开通学生端，不能绑定已有账号。' : '重置后，原密码和现有登录会话将失效。'}学生首次使用临时密码登录后须修改密码。</p>
          <fieldset disabled={busy}>
            <legend className="sr-only">{action}</legend>
            {create && <label className="biz-field">登录账号<input name="identifier" required maxLength={254} defaultValue={login.suggestedIdentifier} placeholder="手机号、邮箱或工号" autoComplete="off" autoCapitalize="none" spellCheck={false} /></label>}
            <label className="biz-field">临时密码<input type="password" name="password" required minLength={12} maxLength={1024} autoComplete="new-password" placeholder="至少 12 个字符" /></label>
            <label className="biz-field">再次输入临时密码<input type="password" name="confirm" required minLength={12} maxLength={1024} autoComplete="new-password" /></label>
          </fieldset>
          <div className={styles.actions}>
            <button type="button" className="text-action" disabled={busy} onClick={() => { setEditing(undefined); setError(''); }}>取消</button>
            <button type="submit" className="biz-primary" disabled={busy}>{busy ? '正在提交…' : create ? '确认开通' : '确认重置'}</button>
          </div>
        </form>}
        {error && <p role="alert">{error}</p>}
      </>;
    }}</QueryState>
  </section>;
}
