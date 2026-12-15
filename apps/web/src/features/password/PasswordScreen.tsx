import { zodResolver } from '@hookform/resolvers/zod';
import { Link } from '@tanstack/react-router';
import type { Session } from '@yanmingtong/api-client';
import { useState } from 'react';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import { ApiFailure, explain } from '../../lib/api';
import { changePassword, logout } from '../../lib/session';
import login from '../login/LoginScreen.module.css';
import styles from './PasswordScreen.module.css';

const encoder = new TextEncoder();
const withinPasswordByteLimit = (value: string) => value.length <= 1024 && encoder.encode(value).length <= 1024;
const schema = z.object({
  oldPassword: z.string().min(1, '请输入当前密码').refine(withinPasswordByteLimit, '当前密码过长'),
  newPassword: z.string().refine(withinPasswordByteLimit, '新密码不能超过 1024 个 UTF-8 字节')
    .refine(value => /^.{12}/su.test(value), '新密码至少需要 12 个字符'),
  confirmation: z.string().min(1, '请再次输入新密码'),
}).refine(values => values.oldPassword !== values.newPassword, { path: ['newPassword'], message: '新密码不能与当前密码相同' })
  .refine(values => values.newPassword === values.confirmation, { path: ['confirmation'], message: '两次输入的新密码不一致' });

const fields = [
  ['oldPassword', '当前密码', 'current-password'],
  ['newPassword', '新密码', 'new-password'],
  ['confirmation', '确认新密码', 'new-password'],
] as const;

export default function PasswordScreen({ session }: { session: Session }) {
  const [leaving, setLeaving] = useState(false);
  const [failure, setFailure] = useState('');
  const { register, handleSubmit, setError, formState: { errors, isSubmitting } } = useForm({
    resolver: zodResolver(schema), defaultValues: { oldPassword: '', newPassword: '', confirmation: '' },
  });
  const busy = isSubmitting || leaving;
  const required = session.mustChangePassword;
  async function leave() {
    setLeaving(true);
    setFailure('');
    try { await logout(); }
    catch (error) { setFailure(explain(error)); setLeaving(false); }
  }
  const submit = handleSubmit(async ({ oldPassword, newPassword }) => {
    setFailure('');
    try { await changePassword(oldPassword, newPassword); }
    catch (error) {
      if (error instanceof ApiFailure && error.problem.code === 'incorrect_password') {
        setError('oldPassword', { type: 'server', message: error.message }, { shouldFocus: true });
      } else setFailure(explain(error));
    }
  });

  return <div className={styles.screen}>
    <header className={login.header}>
      <div className={login.product}><img alt="" src="/brand/symbol.png" /><span>研明通 | 教学管理系统</span></div>
      <button className={login.help} type="button" disabled={busy} onClick={leave}>{leaving ? '正在退出…' : '退出登录'}</button>
    </header>
    <main className={`standalone ${styles.card}`}>
      <p className={styles.owner}>{session.departmentName} · {session.displayName}</p>
      <h1>{required ? '请先修改密码' : '修改密码'}</h1>
      {session.previewAdminBindingId ? <p role="alert">全局预览账号无法修改密码，请退出并联系本机管理员。</p> : <>
        {required && <p>首次登录或管理员重置密码后，请将临时密码改为自己的密码，再进入工作台。</p>}
        <form className={login.form} onSubmit={submit} noValidate aria-label="修改密码">
          {fields.map(([name, label, completion]) => <div key={name} className={styles.field}>
            <label htmlFor={name}>{label}</label>
            <div className={login.control} data-invalid={!!errors[name]}>
              <input id={name} type="password" autoComplete={completion} required readOnly={busy}
                placeholder={name === 'oldPassword' && required ? '请输入本次登录使用的临时密码' : undefined}
                aria-invalid={!!errors[name]} aria-describedby={errors[name] ? `${name}-error` : name === 'newPassword' ? 'password-policy' : undefined}
                {...register(name)} />
            </div>
            {name === 'newPassword' && <p id="password-policy">至少 12 个字符，不超过 1024 个 UTF-8 字节，且不能与当前密码相同。</p>}
            {errors[name] && <p role="alert" id={`${name}-error`}>{errors[name].message}</p>}
          </div>)}
          <p>修改后，所有设备均会退出登录。</p>
          <button type="submit" className={login.submit} disabled={busy}>{isSubmitting ? '正在修改…' : '确认修改并重新登录'}</button>
        </form>
        {!required && !busy && <Link className={styles.back} to={session.systemAdmin ? '/system' : '/home'}>
          {session.systemAdmin ? '取消，返回系统管理' : '取消，返回工作台'}
        </Link>}
      </>}
      {failure && <div className="error-panel" role="alert">{failure}</div>}
    </main>
  </div>;
}
