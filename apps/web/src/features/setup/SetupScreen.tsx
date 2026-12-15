import { zodResolver } from '@hookform/resolvers/zod';
import { Link } from '@tanstack/react-router';
import { createApiClient } from '@yanmingtong/api-client';
import { useEffect, useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useSession } from '../../lib/session';
import { Failure, Loading } from '../../ui/Feedback';
import { isLoginIdentifier, trimIdentifier } from '../login/identifier';
import login from '../login/LoginScreen.module.css';
import styles from './SetupScreen.module.css';

const api = createApiClient(() => undefined);
const anonymous = { credentials: 'omit', cache: 'no-store' } as const;
type Outcome = 'closed' | 'success';
type Status = 'checking' | 'available' | Outcome | { error: unknown };

function useBootstrapStatus(enabled = true) {
  const [status, setStatus] = useState<Status>('checking');
  useEffect(() => {
    if (!enabled || status !== 'checking') return;
    const request = new AbortController();
    async function check() {
      try {
        const result = dataOrThrow(await api.GET('/system/bootstrap', { ...anonymous, signal: request.signal }));
        if (!request.signal.aborted) setStatus(result.available === true ? 'available' : 'closed');
      } catch (error) {
        if (!request.signal.aborted) setStatus({ error });
      }
    }
    void check();
    return () => request.abort();
  }, [enabled, status]);
  return [status, setStatus] as const;
}

export function SetupLink() {
  const signedOut = useSession().state === 'anonymous';
  const [status] = useBootstrapStatus(signedOut);
  return signedOut && status === 'available' ? <Link to="/setup" className={styles.entry}>初始化系统</Link> : null;
}

const encoder = new TextEncoder();
const displayName = (label: string) => z.string().trim().min(1, `请输入${label}`)
  .regex(/^[^\p{Cc}]{0,128}$/u, `${label}不能超过 128 个字符，且不能包含控制字符`);
const schema = z.object({
  code: z.string().trim().regex(/^[A-Za-z0-9_-]{43}$/, '请输入完整的 43 位初始化码，区分大小写'),
  name: displayName('管理员姓名'),
  identifier: z.string().refine(isLoginIdentifier, '请输入正确的手机号 / 邮箱 / 工号').transform(trimIdentifier),
  department: z.string().trim().regex(/^[A-Z0-9][A-Z0-9_-]{0,47}$/, '请输入 1–48 位大写字母或数字，可在首位之后使用 - 或 _'),
  departmentName: displayName('部门名称'),
  password: z.string().refine(value => /^.{12}/su.test(value) && /\S/u.test(value), '临时密码至少需要 12 个字符，不能全为空格')
    .refine(value => value.length <= 1024 && encoder.encode(value).length <= 1024, '临时密码不能超过 1024 个 UTF-8 字节'),
  confirmation: z.string().min(1, '请再次输入临时密码'),
}).refine(values => values.password === values.confirmation, { path: ['confirmation'], message: '两次输入的临时密码不一致' });

const fields = [
  ['code', '一次性初始化码', '粘贴最新生成的初始化码', 'password', 'off'],
  ['name', '管理员姓名', '请输入姓名', 'text', 'name'],
  ['identifier', '登录账号', '手机号 / 邮箱 / 工号', 'text', 'username'],
  ['department', '部门代码', '如 TEACHING', 'text', 'off'],
  ['departmentName', '部门名称', '如 教学部', 'text', 'off'],
  ['password', '临时密码', '至少 12 个字符', 'password', 'new-password'],
  ['confirmation', '确认临时密码', '再次输入临时密码', 'password', 'new-password'],
] as const;

function CodeHelp() {
  return <details className={styles.help}>
    <summary>如何获取初始化码？</summary>
    <p>在部署服务器的项目根目录，按部署方式执行其中一条命令。只需在此页填写输出的初始化码，不要输入服务器密码。</p>
    <p>本机 HTTP</p>
    <code>docker compose --env-file infra/.env -f infra/compose.yaml --profile local-http exec http-api /app/account bootstrap</code>
    <p>HTTPS</p>
    <code>docker compose --env-file infra/.env -f infra/compose.yaml exec api /app/account bootstrap</code>
    <p>请勿分享初始化码。如已过期或泄露，请重新执行命令，旧码将立即失效。</p>
  </details>;
}

function SetupForm({ onFinish }: { onFinish: (outcome: Outcome) => void }) {
  const [failure, setFailure] = useState('');
  const { register, handleSubmit, resetField, setError, formState: { errors, isSubmitting } } = useForm({
    resolver: zodResolver(schema), defaultValues: { code: '', password: '', confirmation: '' },
  });
  const submit = handleSubmit(async ({ code, name, identifier, department, departmentName, password }) => {
    setFailure('');
    // A rejected or interrupted request must not repopulate the secrets on retry.
    resetField('code');
    resetField('password');
    resetField('confirmation');
    try {
      const { response, error } = await api.POST('/system/bootstrap', {
        ...anonymous, body: { code, name, identifier, department, departmentName, password },
      });
      if (response.status === 204) { onFinish('success'); return; }
      if (response.status === 409 && error?.code === 'conflict') { onFinish('closed'); return; }
      if (error?.code === 'invalid_bootstrap_code') {
        setError('code', { type: 'server', message: '初始化码错误或已过期。请使用最新的初始化码，或在部署服务器重新生成。' }, { shouldFocus: true });
        return;
      }
      if (error) throw new ApiFailure(response.status, error);
      setFailure('未能确认初始化结果，请刷新页面后再试。');
    } catch (error) {
      setFailure(explain(error));
    }
  });

  return <>
    <p>创建首个部门和超级管理员。初始化只能完成一次，首次登录必须修改临时密码。</p>
    <CodeHelp />
    <form className={login.form} method="post" noValidate onSubmit={submit} aria-label="初始化系统">
      <div className={styles.grid}>
        {fields.map(([key, label, placeholder, type, completion]) => {
          const id = `setup-${key}`;
          const error = errors[key];
          return <div key={key} className={styles.field}>
            <label htmlFor={id}>{label}</label>
            <div className={login.control} data-invalid={!!error}>
              <input id={id} type={type} placeholder={placeholder} required readOnly={isSubmitting}
                autoComplete={completion} autoCapitalize={key === 'department' ? 'characters' : 'none'} spellCheck={false}
                aria-invalid={!!error} aria-describedby={error ? `${id}-error` : key === 'code' || key === 'password' ? `${id}-hint` : undefined}
                {...register(key)} />
            </div>
            {key === 'code' && <p id={`${id}-hint`}>有效期 15 分钟，重新生成后旧码失效。</p>}
            {key === 'password' && <p id={`${id}-hint`}>建议混用大小写字母、数字和符号。</p>}
            {error && <p role="alert" id={`${id}-error`}>{error.message}</p>}
          </div>;
        })}
      </div>
      {failure && <div className="error-panel" role="alert">{failure}</div>}
      <button className={login.submit} type="submit" disabled={isSubmitting}>{isSubmitting ? '正在初始化…' : '创建超级管理员'}</button>
    </form>
  </>;
}

export default function SetupScreen() {
  const [status, setStatus] = useBootstrapStatus();
  return <div className={styles.screen}>
    <header className={login.header}>
      <div className={login.product}><img alt="" src="/brand/symbol.png" /><span>研明通 | 教学管理系统</span></div>
    </header>
    <main className={`standalone ${styles.card}`}>
      <h1 aria-live="polite">{status === 'success' ? '初始化成功' : status === 'closed' ? '初始化入口已关闭' : '初始化系统'}</h1>
      {status === 'checking' && <Loading>正在检查初始化状态…</Loading>}
      {typeof status === 'object' && <Failure error={status.error} retry={() => setStatus('checking')} />}
      {status === 'available' && <SetupForm onFinish={setStatus} />}
      {status === 'success' && <p>超级管理员已创建。请使用刚设置的账号和临时密码登录，首次登录必须修改密码。</p>}
      {status === 'closed' && <p>系统已有数据，无法重复初始化。请使用已有账号登录。</p>}
      <Link className={styles.back} to="/login" search={{}} replace>返回登录</Link>
    </main>
  </div>;
}
