import { useRouter } from '@tanstack/react-router';
import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useWorkspace } from '../lib/workspace';
import { ApiFailure } from '../lib/api';
import { Loading, Failure } from './Feedback';

const publicPath = /^\/public(?:[/?#]|$)/;
/** Internal resource links retain normal open-in-new-tab and keyboard behavior. */
export function PageLink({ to, children, className, current }: { to: string; children: ReactNode; className?: string; current?: boolean }) {
  const router = useRouter();
  if (!to.startsWith('/') || to.startsWith('//') || to.includes('\\')) throw new Error('业务链接必须是站内路径');
  return <a href={to} className={className} aria-current={current ? 'page' : undefined} onClick={e => {
    // Crossing into the anonymous catalogue discards the authenticated document,
    // including its identity rechecks, notification stream and private query cache.
    if (publicPath.test(to) !== publicPath.test(location.pathname)) return;
    if (!e.defaultPrevented && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
      e.preventDefault(); void router.navigate({ href: to });
    }
  }}>{children}</a>;
}
export function PageTitle({ eyebrow, title, children }: { eyebrow?: string; title: string; children?: ReactNode }) {
  return <header className="page-intro">{eyebrow && <p className="eyebrow">{eyebrow}</p>}<h1>{title}</h1>{children && <div className="biz-note">{children}</div>}</header>;
}
export function Panel({ title, children, actions }: { title: string; children: ReactNode; actions?: ReactNode }) {
  return <section className="panel"><div className="panel-heading"><h2>{title}</h2>{actions}</div>{children}</section>;
}
export function QueryState<T>({ query, children }: { query: { isPending: boolean; isError: boolean; data: T | undefined; error: unknown; refetch: () => unknown }; children: (data: T) => ReactNode }) {
  if (query.isError) return <Failure error={query.error} retry={() => void query.refetch()} />;
  if (query.isPending || query.data === undefined) return <Loading />;
  return <>{children(query.data)}</>;
}
export function Pager({ next, cursor, onChange }: { next?: string; cursor?: string; onChange: (cursor: string | undefined) => void }) {
  return cursor || next ? <nav className="pager" aria-label="记录分页">{cursor && <button type="button" className="button outline" onClick={() => onChange(undefined)}>返回首页</button>}{next && <button type="button" className="button outline" onClick={() => onChange(next)}>下一页</button>}</nav> : null;
}
export function DownloadFile({ id, children = '下载附件' }: { id: string; children?: ReactNode }) {
  const {api, session} = useWorkspace();
  const request = useRef<AbortController | null>(null);
  const [error,setError] = useState<unknown>(), [busy,setBusy] = useState(false);
  useEffect(() => () => { request.current?.abort(); }, [id]);
  if (session.systemPreview) return <span className="biz-note">{children}（预览中不可下载）</span>;
  async function download() {
    if (request.current) return;
    const work = new AbortController(); request.current = work; setError(undefined); setBusy(true);
    try {
      const result = await api.GET('/files/{id}/access', {params:{path:{id}}, parseAs:'blob', cache:'no-store', signal:work.signal});
      if (result.error) throw new ApiFailure(result.response.status, result.error);
      if (!result.response.ok || !result.data || !['application/pdf','image/png','image/jpeg','video/mp4'].includes(result.data.type)) throw new Error('未收到授权附件');
      const cd=result.response.headers.get('Content-Disposition') || '';
      const encoded=/filename\*=UTF-8''([^;]+)/i.exec(cd)?.[1];
      const name = encoded ? decodeURIComponent(encoded) : /filename="([^"]+)"|filename=([^;\s]+)/i.exec(cd)?.slice(1).find(Boolean);
      work.signal.throwIfAborted();
      const url=URL.createObjectURL(result.data), a=document.createElement('a');
      a.href=url; a.download=(name || '附件').replace(/[\\/\u0000-\u001f\u007f]/g,'_'); a.click();
      window.setTimeout(()=>URL.revokeObjectURL(url),1000);
    } catch (cause) { if (!work.signal.aborted) setError(cause); }
    finally { request.current = null; if (!work.signal.aborted) setBusy(false); }
  }
  return <><a href={`/api/v1/files/${encodeURIComponent(id)}/access`} download referrerPolicy="no-referrer" aria-busy={busy} onClick={e=>{if(!e.metaKey&&!e.ctrlKey&&!e.shiftKey&&!e.altKey){e.preventDefault();void download();}}}>{children}</a>{error != null && <Failure error={error}/>}</>;
}
