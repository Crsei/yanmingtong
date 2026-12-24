import { useEffect, useRef, useState, type FormEvent } from 'react';
import * as Dialog from '@radix-ui/react-dialog';
import { zodResolver } from '@hookform/resolvers/zod';
import { useForm } from 'react-hook-form';
import { z } from 'zod';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { SetupLink } from '../setup/SetupScreen';
import { BrandRail } from './BrandRail';
import { isSignInName, trimIdentifier } from './identifier';
import styles from './LoginScreen.module.css';

type LoginInput = components['schemas']['LoginInput'];
type Binding = components['schemas']['BindingChoice'];
type LoginScreenProps = { onLogin: (input: LoginInput) => Promise<void> };
const schema = z.object({
  identifier: z.string().refine(isSignInName, '请输入正确的手机号 / 邮箱 / 工号或员工姓名').transform(trimIdentifier),
  password: z.string().min(1, '密码不能为空'),
});
const rememberKey = 'yanmingtong.rememberedIdentifier';

function rememberedIdentifier(): string {
  try { return localStorage.getItem(rememberKey) ?? ''; }
  catch { return ''; }
}
function rememberIdentifier(identifier: string | null) {
  try {
    if (identifier === null) localStorage.removeItem(rememberKey);
    else localStorage.setItem(rememberKey, identifier);
  } catch { /* Storage is optional; never interrupt sign-in when unavailable. */ }
}

function AdminHelp({ label, className }: { label: string; className?: string }) {
  return <Dialog.Root>
    <Dialog.Trigger asChild><button type="button" className={className}>{label}</button></Dialog.Trigger>
    <Dialog.Portal>
      <Dialog.Overlay className={styles.overlay} />
      <Dialog.Content className={styles.dialog}>
        <Dialog.Title>联系管理员</Dialog.Title>
        <Dialog.Description>学生请联系本人学管，员工请联系部门负责人或超级管理员，申请开通账号或重置密码。请勿向任何人提供原密码。</Dialog.Description>
        <Dialog.Close asChild><button type="button" className={styles.dialogClose}>关闭</button></Dialog.Close>
      </Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}

function Header() {
  return (
    <header className={styles.header}>
      <div className={styles.product}><img alt="" src="/brand/symbol.png" /><span>研明通 | 教学管理系统</span></div>
      <AdminHelp label="联系管理员" className={styles.help} />
    </header>
  );
}

export function LoginScreen({ onLogin }: LoginScreenProps) {
  const [initialIdentifier] = useState(rememberedIdentifier);
  const [remember, setRemember] = useState(Boolean(initialIdentifier));
  const [revealed, setRevealed] = useState(false);
  const [choices, setChoices] = useState<Binding[]>([]);
  const [selected, setSelected] = useState('');
  const [feedback, setFeedback] = useState<{ text: string; forBinding?: boolean } | null>(null);
  const alertRef = useRef<HTMLParagraphElement>(null);
  const firstChoice = useRef<HTMLInputElement>(null);
  const submitting = useRef(false);
  const { register, handleSubmit, setError, clearErrors, formState: { errors, isSubmitting } } = useForm({
    resolver: zodResolver(schema), defaultValues: { identifier: initialIdentifier, password: '' },
  });

  useEffect(() => {
    if (feedback?.forBinding) firstChoice.current?.focus();
    else if (feedback) alertRef.current?.focus();
  }, [feedback]);

  function clearChoices() {
    setSelected('');
    setChoices(previous => previous.length ? [] : previous);
  }
  function credentialChanged() {
    clearChoices();
    setFeedback(null);
    if (errors.password?.type === 'server') clearErrors('password');
    if (errors.identifier?.type === 'server') clearErrors('identifier');
  }
  async function login(credentials: z.output<typeof schema>) {
    if (choices.length && !selected) {
      setFeedback({ forBinding: true, text: '请选择本次登录使用的身份' });
      return;
    }
    setFeedback(null);
    try {
      await onLogin(selected ? { ...credentials, bindingId: selected } : credentials);
      // The parent may already have replaced this screen with the workspace.
      rememberIdentifier(remember ? credentials.identifier : null);
    } catch (error) {
      if (!(error instanceof ApiFailure)) {
        setFeedback({ text: '网络连接失败，请检查网络后重新登录。' });
        return;
      }
      const { code, message, bindings, fields } = error.problem;
      if (code === 'binding_required' && bindings?.length) {
        setChoices(bindings);
        setSelected('');
        setFeedback({ forBinding: true, text: message });
        return;
      }
      if (error.status === 401 || code === 'inactive_binding') clearChoices();
      if (fields?.identifier || fields?.password) {
        for (const field of ['identifier', 'password'] as const) {
          if (fields[field]) setError(field, { type: 'server', message: fields[field] }, { shouldFocus: field === 'identifier' || !fields.identifier });
        }
        return;
      }
      setFeedback({ text: message });
    }
  }
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (submitting.current) return;
    submitting.current = true;
    void handleSubmit(login)(event).finally(() => { submitting.current = false; });
  }

  return (
    <div className={styles.page}>
      <Header />
      <div className={styles.body}>
        <BrandRail />
        <main className={styles.pane}>
          <div className={styles.content}>
            <p className={styles.welcome} lang="en">Welcome back</p>
            <h1>欢迎回来</h1>
            <p className={styles.subtitle}>员工可用姓名登录，重名请使用工号、手机号或邮箱。</p>
            <form aria-label="账号登录" className={styles.form} noValidate onSubmit={submit}>
              <div className={styles.field}>
                <label htmlFor="login-identifier">账号</label>
                <div className={styles.control} data-invalid={!!errors.identifier}>
                  <img alt="" src="/brand/user.svg" />
                  <input id="login-identifier" type="text" placeholder="员工姓名 / 手机号 / 邮箱 / 工号" required
                    autoComplete="username" autoCapitalize="none" spellCheck={false} readOnly={isSubmitting}
                    aria-invalid={!!errors.identifier} aria-describedby={errors.identifier ? 'login-identifier-error' : undefined}
                    {...register('identifier', { onChange: credentialChanged })} />
                </div>
                {errors.identifier && <p id="login-identifier-error" className={styles.fieldError} role="alert">{errors.identifier.message}</p>}
              </div>
              <div className={`${styles.field} ${styles.password}`}>
                <label htmlFor="login-password">密码</label>
                <div className={styles.control} data-invalid={!!errors.password}>
                  <input id="login-password" type={revealed ? 'text' : 'password'} placeholder="请输入密码" required
                    autoComplete="current-password" readOnly={isSubmitting} aria-invalid={!!errors.password}
                    aria-describedby={errors.password ? 'login-password-error' : undefined} {...register('password', { onChange: credentialChanged })} />
                  <button type="button" className={styles.reveal} aria-label={revealed ? '隐藏密码' : '显示密码'}
                    aria-controls="login-password" aria-pressed={revealed} onClick={() => setRevealed(!revealed)}><img alt="" src="/brand/eye.svg" /></button>
                </div>
                {errors.password && <p id="login-password-error" className={styles.fieldError} role="alert">{errors.password.message}</p>}
              </div>
              {choices.length > 0 && (
                <fieldset className={styles.binding}>
                  <legend>选择登录身份</legend>
                  {feedback?.forBinding && <p role="status" id="login-binding-prompt">{feedback.text}</p>}
                  {choices.map((binding, i) => (
                    <label key={binding.id}>
                      <input type="radio" name="login-binding" value={binding.id} checked={selected === binding.id}
                        aria-describedby={feedback?.forBinding ? 'login-binding-prompt' : undefined}
                        aria-disabled={isSubmitting} ref={i === 0 ? firstChoice : undefined}
                        onChange={() => { if (!submitting.current) { setSelected(binding.id); setFeedback(null); } }} />
                      <span>
                        <strong>{binding.departmentName}（{binding.departmentCode}） · {roleLabel(binding.role)}</strong>
                        {(binding.majorName || binding.majorCode) && <small>专业：{binding.majorName}{binding.majorCode && `（${binding.majorCode}）`}</small>}
                      </span>
                    </label>
                  ))}
                </fieldset>
              )}
              {feedback && !feedback.forBinding && <p ref={alertRef} role="alert" tabIndex={-1} className={styles.notice}>{feedback.text}</p>}
              <div className={styles.options}>
                <label className={styles.remember}>
                  <input type="checkbox" checked={remember} disabled={isSubmitting} onChange={event => {
                    setRemember(event.target.checked);
                    if (!event.target.checked) rememberIdentifier(null);
                  }} />记住账号
                </label>
                <AdminHelp label="忘记密码请联系管理员" className={styles.forgot} />
              </div>
              <button type="submit" className={styles.submit} disabled={isSubmitting}>{isSubmitting ? '登录中…' : '登录'}</button>
            </form>
            <SetupLink />
            <p className={styles.assistance}>学生账号请联系学管开通</p>
            <p className={styles.privacy}>登录即表示同意隐私政策与服务条款</p>
          </div>
          <div className={styles.wordmarkArea}><img alt="Yanming.sci" src="/brand/wordmark.png" /></div>
        </main>
      </div>
    </div>
  );
}
