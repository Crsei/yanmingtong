import { useQuery } from '@tanstack/react-query';
import { useRouter } from '@tanstack/react-router';
import type { components } from '@yanmingtong/api-client';
import { useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { switchPreview } from '../../lib/session';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, QueryState } from '../../ui/Business';
import { Empty, Failure } from '../../ui/Feedback';
import { entriesFor } from './PortalLayout';
import PreviewRole, { previewRoles } from './PreviewRole';

type Target = components['schemas']['PreviewTarget'];

export default function PreviewConsole() {
  const { api, session } = useWorkspace();
  const query = useQuery({ queryKey: ['portal', 'preview', session.bindingId],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sessions/preview', { signal })) });
  return <>
    <div className="preview-title"><h1>全局预览台</h1><span>本机只读</span></div>
    <p className="preview-note">选择部门，点击角色进入工作台，或直接打开下方页面。预览不会提交业务变更。</p>
    <QueryState query={query}>{targets => targets.length
      ? <Directory targets={targets} />
      : <Empty title="暂无可预览的身份">请核对演示账号是否仍在授权期内。</Empty>}
    </QueryState>
  </>;
}

function Directory({ targets }: { targets: Target[] }) {
  const { session } = useWorkspace();
  const router = useRouter();
  const [department, setDepartment] = useState(session.departmentId);
  const [term, setTerm] = useState('');
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<unknown>();
  const departments = new Map(targets.map(t => [t.departmentId, t.departmentName]));
  const selected = departments.has(department) ? department : departments.keys().next().value;
  const cards = targets.filter(t => t.departmentId === selected)
    .sort((a, b) => previewRoles.indexOf(a.role) - previewRoles.indexOf(b.role))
    .map(target => {
      const name = roleLabel(target.role);
      const matches = `${name} ${target.displayName}`.includes(term.trim());
      // Named dividend access is checked only inside the selected workspace.
      const entries = entriesFor(target.role, false).filter(item => item.path !== '/home' && item.path !== '/student'
        && (matches || item.title.includes(term.trim())));
      return { target, name, entries };
    }).filter(card => card.entries.length);

  async function open(target: Target, href: string) {
    setPending(true);
    setError(undefined);
    try {
      if (target.bindingId !== session.bindingId) await switchPreview(target.bindingId);
      await router.navigate({ href });
    } catch (cause) {
      setError(cause);
      setPending(false);
    }
  }

  return <>
    <div className="preview-controls">
      <div role="group" aria-label="演示部门">
        {[...departments].map(([id, name]) => <button type="button" key={id} aria-pressed={id === selected}
          disabled={pending} onClick={() => { setDepartment(id); setError(undefined); }}>{name}</button>)}
      </div>
      <label><img src="/workspace/Search.svg" alt="" width="16" height="16" />
        <input type="search" aria-label="搜索角色或页面" placeholder="搜索角色或页面" value={term} onChange={e => setTerm(e.target.value)} />
      </label>
    </div>
    {error != null && <Failure error={error} />}
    {pending && <p className="state-line" role="status">正在核对预览身份…</p>}
    {!cards.length && <Empty title="没有匹配的角色或页面"><button type="button" className="button outline" onClick={() => setTerm('')}>清空搜索</button></Empty>}
    <div className="preview-cards" aria-busy={pending}>
      {cards.map(({ target, name, entries }) => <section key={target.bindingId} aria-label={name}>
        <PreviewRole role={target.role} displayName={target.displayName} current={session.bindingId === target.bindingId}
          disabled={pending} onClick={() => void open(target, '/home')} />
        <div className="preview-links">{entries.map(({ path, title }) => path === '/public' || path.startsWith('/public/')
          ? <PageLink key={path} to={path}>{title}</PageLink>
          : <button key={path} type="button" disabled={pending} onClick={() => void open(target, path)}>{title}</button>)}</div>
      </section>)}
    </div>
  </>;
}
