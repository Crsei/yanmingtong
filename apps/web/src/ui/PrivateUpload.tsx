import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { components } from '@yanmingtong/api-client';
import { workspacePreview } from '../features/portal/availability';
import { ApiFailure, dataOrThrow, explain } from '../lib/api';
import { useWorkspace } from '../lib/workspace';

type S = components['schemas'];
type FileType = S['FileView']['contentType'];
type Purpose = NonNullable<S['UploadInput']['purpose']>;
type Props = {
  purpose: Purpose; resourceId?: string; departmentId?: string; imageOnly?: boolean;
  label: string; picker?: ReactNode; disabled?: boolean;
  onReady: (file: S['FileView'] | null) => void;
  onPendingChange?: (pending: boolean) => void;
};
const allowed = ['image/jpeg','image/png','application/pdf'] as const;
function mime(value: string): value is FileType { return allowed.some(type => type === value); }
interface Pending { file: File; key: string; type: FileType; hash?: string; staged?: string }
const stepText = { hashing: '校验文件', signing: '申请短期授权', putting: '传输文件', confirming: '确认私有文件' };
// The resource identity is part of a draft, just like the session identity. Never send a late confirmation to a new owner.
export function PrivateUpload(props: Props) {
  const { session } = useWorkspace();
  if (session.systemPreview) return <span className="biz-note">{props.label}（预览中不可上传）</span>;
  const departmentId = props.departmentId ?? session.departmentId;
  const imageOnly = props.purpose === 'promotion_image' || !!props.imageOnly;
  return <Upload key={`${session.bindingId}:${departmentId}:${props.purpose}:${props.resourceId ?? ''}:${imageOnly}`}
    {...props} departmentId={departmentId} imageOnly={imageOnly}/>;
}
function Upload({purpose, resourceId, departmentId, imageOnly, label, picker, disabled, onReady, onPendingChange}: Props & {departmentId: string}) {
  const {api} = useWorkspace();
  const request = useRef<AbortController | null>(null);
  const pending = useRef<Pending | null>(null);
  const notify = useRef(onReady); notify.current = onReady;
  const input = useRef<HTMLInputElement>(null);
  const [step,setStep] = useState<keyof typeof stepText>();
  const [error,setError] = useState('');
  const [ready,setReady] = useState<S['FileView']>();
  useEffect(() => { notify.current(null); return () => { request.current?.abort(); request.current = null; }; }, []);
  function reset() {
    request.current?.abort(); request.current = null; pending.current = null;
    setStep(undefined); setError(''); setReady(undefined); notify.current(null); onPendingChange?.(false);
  }
  function clearSelection() {
    reset();
    if (input.current) {
      input.current.value = '';
      input.current.focus();
    }
  }
  async function send(draft: Pending) {
    if (request.current) return;
    const work = new AbortController(); request.current = work;
    const {signal} = work;
    try {
      setError('');
      if (!draft.staged) {
        if (!draft.hash) {
          setStep('hashing');
          const digest = await crypto.subtle.digest('SHA-256', await draft.file.arrayBuffer());
          signal.throwIfAborted(); draft.hash = Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2,'0')).join('');
        }
        setStep('signing');
        const common = {departmentId, filename:draft.file.name, size:draft.file.size, contentType:draft.type, sha256:draft.hash};
        const body: S['UploadInput'] = purpose === 'contract_original' ? {...common,purpose,leadId:resourceId!} : purpose === 'department_material' ? {...common,purpose} : {...common,purpose,resourceId:resourceId!};
        const ticket = dataOrThrow(await api.POST('/uploads',{body, params:{header:{'Idempotency-Key':draft.key}}, signal}));
        const url = new URL(ticket.url);
        const localUpload = workspacePreview && url.protocol === 'http:' && location.hostname === 'localhost' && url.origin === location.origin;
        if ((url.protocol !== 'https:' && !localUpload) || url.username || url.password || !/^\/[^/]+\/staging\/[^/]+$/.test(url.pathname) || !url.searchParams.has('X-Amz-Signature')) throw new Error('收到无效的私有上传地址');
        setStep('putting');
        const put = await fetch(url, {method:'PUT',body:draft.file,headers:ticket.headers,credentials:'omit',redirect:'error',referrerPolicy:'no-referrer',cache:'no-store',signal});
        if (!put.ok) throw new Error(`文件未传入存储（HTTP ${put.status}），可重新申请上传授权。`);
        signal.throwIfAborted(); draft.staged = ticket.id;
      }
      setStep('confirming');
      const file = dataOrThrow(await api.POST('/uploads/{id}/complete',{params:{path:{id:draft.staged}},signal}));
      signal.throwIfAborted(); setReady(file); notify.current(file); pending.current = null; onPendingChange?.(false);
    } catch (cause) {
      if (!signal.aborted) {
        if (cause instanceof ApiFailure && cause.problem.code === 'upload_missing') draft.staged = undefined;
        setError(cause instanceof ApiFailure ? explain(cause) : cause instanceof Error && !(cause instanceof TypeError) ? cause.message : '网络连接中断，请重试当前步骤。');
      }
    } finally { if (request.current === work) { request.current = null; setStep(undefined); } }
  }
  const missing = purpose !== 'department_material' && !resourceId;
  const formats = imageOnly ? 'PNG 或 JPEG' : 'PDF、PNG 或 JPEG';
  return <div className="biz-upload"><label className={picker ? 'biz-file-picker' : 'biz-field'}>{picker ?? label}<input type="file" aria-label={label} ref={input} accept={imageOnly ? 'image/png,image/jpeg' : allowed.join(',')} disabled={disabled || missing || !!step} onChange={e=>{
    const file=e.currentTarget.files?.[0]; reset(); if (!file) return;
    onPendingChange?.(true);
    if (!mime(file.type) || (imageOnly && file.type === 'application/pdf') || file.size < 1 || file.size > 10*1024*1024) {setError(`请选择非空 ${formats} 文件，最大 10 MiB。`); return;}
    const draft={file,key:crypto.randomUUID(),type:file.type}; pending.current=draft; void send(draft);
  }}/></label><small>{formats} · 最大 10 MiB</small>
  {step && <p role="status">{stepText[step]}… <button type="button" className="text-action" onClick={clearSelection}>取消上传</button></p>}
  {error && <p role="alert">{error} {pending.current && !step && <button type="button" className="button outline" disabled={disabled} onClick={()=>{if(pending.current)void send(pending.current);}}>{pending.current.staged?'重试确认':'重试上传'}</button>}</p>}
  {ready && <p role="status">已确认：{ready.filename}</p>}
  {!picker && (error || ready) && <button type="button" className="text-action" disabled={disabled} onClick={clearSelection}>移除所选文件</button>}
  </div>;
}
