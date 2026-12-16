import { useEffect, useRef, useState } from 'react';
import { ApiFailure, explain } from '../../lib/api';
import type { S } from './view';

function saveFile(file:S['B5CAttachment']) {
  const bytes = Uint8Array.from(atob(file.data), c => c.charCodeAt(0));
  const url = URL.createObjectURL(new Blob([bytes], { type:'application/octet-stream' }));
  try {
    const a = document.createElement('a');
    const name = file.name.replace(/[\\/:*?"<>|\u0000-\u001f\u007f\u202a-\u202e\u2066-\u2069]/g, '_').replace(/^[.\s]+|[.\s]+$/g,'').slice(0,180) || '附件';
    a.href = url;
    // Never turn server-provided executable or active-document names into navigable content.
    a.download = /\.(pdf|png|jpe?g|gif|webp|txt|docx|xlsx|pptx|zip)$/i.test(name) ? name : `${name}.download`;
    document.body.append(a); try { a.click(); } finally { a.remove(); }
  } finally { window.setTimeout(() => URL.revokeObjectURL(url), 1000); }
}

type Read<T> = (signal:AbortSignal)=>Promise<T>;
export function Reader({ read, attachment, readLabel, downloadLabel, publicOnly=false }: {
  read:Read<S['B5CContent']>; attachment?:Read<S['B5CAttachment']>; readLabel:string; downloadLabel:string; publicOnly?:boolean;
}) {
  const [content,setContent] = useState<S['B5CContent']>();
  const [busy,setBusy] = useState(false);
  const [error,setError] = useState('');
  const op = useRef<AbortController | null>(null);
  useEffect(() => () => { op.current?.abort(); }, []);
  async function request(download?:Read<S['B5CAttachment']>) {
    if (op.current) return;
    const controller = new AbortController(); op.current = controller;
    setError(''); setBusy(true);
    if (!download) setContent(undefined);
    try {
      if (download) {
        const file = await download(controller.signal);
        if (!controller.signal.aborted) saveFile(file);
      } else {
        const full = await read(controller.signal);
        if (!controller.signal.aborted) setContent(full);
      }
    } catch (e) {
      if (!controller.signal.aborted) {
        setContent(undefined);
        setError(e instanceof ApiFailure && e.status === 404 ? publicOnly ? '本版本未开放公开全文或附件，或内容已撤下。' : '当前身份没有可用的内容或附件，请核对授权、有效期及出版状态。' : explain(e));
      }
    } finally { op.current = null; if (!controller.signal.aborted) setBusy(false); }
  }
  return <div><div className="biz-actions"><button type="button" className="button outline" disabled={busy} onClick={() => void request()}>{readLabel}</button>
    {content && <button type="button" className="button outline" disabled={busy} onClick={() => {setContent(undefined); setError('');}}>收起全文</button>}</div>
    {busy && <p role="status">正在核验当前出版版本与访问权限…</p>}{error && <p role="alert">{error}</p>}
    {content && <article><h3>{content.title}</h3><p className="biz-note">全文 · 出版修订 {content.revision}</p><p style={{whiteSpace:'pre-wrap',overflowWrap:'anywhere'}}>{content.body}</p>
      {content.hasAttachment && attachment && <button type="button" className="button outline" disabled={busy} onClick={() => void request(attachment)}>{downloadLabel}</button>}</article>}
  </div>;
}
