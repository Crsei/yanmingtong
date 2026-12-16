import { Link, useRouter } from '@tanstack/react-router';
import type { components, Session } from '@yanmingtong/api-client';
import { useEffect, useMemo, useRef, useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { enterSystemPreview, leaveSystemPreview, logout, scopedApi } from '../../lib/session';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { pages, type Role } from '../portal/catalog';
import { entriesFor } from '../portal/PortalLayout';
import PreviewRole, { previewRoles } from '../portal/PreviewRole';
import SystemHeader from './SystemHeader';
import styles from './GlobalWorkspace.module.css';

type Department = components['schemas']['SystemDepartment'];
type Target = Department['targets'][number];
type PreviewInput = components['schemas']['SystemPreviewInput'];
type Action = { kind: 'enter'; target: PreviewInput; href: string } | { kind: 'return' | 'logout' };

// The menu determines reachable destinations; the catalogue adds search aliases only.
const titles = new Map(pages.map(page => [page.path, page.title]));
const roles = previewRoles.map(role => {
  const name = roleLabel(role);
  const entries = entriesFor(role, false);
  const home = entries.find(item => item.path === '/home');
  return {
    role, name, keywords: `${name} ${role} ${home?.title ?? ''} ${role === 'teacher' ? '教师' : ''}`,
    links: entries.filter(item => item !== home).map(({ path, title }) => ({
      path, title, keywords: `${title} ${titles.get(path) ?? ''}`.toLowerCase(),
    })),
  };
});

export default function GlobalWorkspace({ session }: { session: Session }) {
  const router = useRouter();
  const [departments, setDepartments] = useState<Department[]>();
  const [loadError, setLoadError] = useState<unknown>();
  const [revision, refresh] = useState(0);
  const [action, setAction] = useState<Action['kind']>();
  const [error, setError] = useState<unknown>();
  useEffect(() => {
    const controller = new AbortController();
    const { signal } = controller;
    async function load() {
      try {
        const result = dataOrThrow(await scopedApi(session).GET('/system/workspace', { signal, cache: 'no-store' }));
        if (!signal.aborted) {
          setLoadError(undefined);
          setDepartments(result);
        }
      } catch (cause) {
        if (!signal.aborted) setLoadError(cause);
      }
    }
    void load();
    return () => controller.abort();
  }, [session, revision]);

  // Session rotation unmounts this directory. Keep navigation in the same async
  // operation, not an effect or a mutation callback tied to the old component.
  async function run(request: Action) {
    setAction(request.kind);
    setError(undefined);
    try {
      if (request.kind === 'enter') {
        await enterSystemPreview(request.target);
        await router.navigate({ href: request.href });
      } else if (request.kind === 'return') {
        await leaveSystemPreview();
        await router.navigate({ to: '/system' });
      } else {
        await logout();
      }
    } catch (cause) {
      setError(cause);
      setAction(undefined);
    }
  }

  return <div className="workspace">
    <SystemHeader session={session} pending={!!action} leaving={action === 'logout'} onLogout={() => run({ kind: 'logout' })}>
      {session.systemPreview
        ? <button type="button" className="header-action" onClick={() => run({ kind: 'return' })}>返回系统管理</button>
        : <Link className="header-action" to="/system">返回系统管理</Link>}
    </SystemHeader>
    <main id="system-main" className="workspace-main" tabIndex={-1}>
      <div className="preview-title"><h1>全局工作台</h1><span>只读预览</span></div>
      <p className="preview-note">选择部门和身份后，点击角色进入工作台，或直接打开页面。详情请从列表进入。岗位预览不关联个人，个人数据为空。</p>
      {error != null && <Failure error={error} />}
      {action === 'enter' && <Loading>正在切换预览身份…</Loading>}
      {action === 'return' && <Loading>正在返回系统管理…</Loading>}
      {loadError != null ? <Failure error={loadError} retry={() => { setLoadError(undefined); refresh(n => n + 1); }} />
        : !departments ? <Loading>正在读取部门和身份…</Loading>
        : !departments.length ? <Empty title="暂无可预览的部门">请返回系统管理查看部门设置。</Empty>
        : <Directory session={session} departments={departments} pending={!!action}
            open={(target, href) => run({ kind: 'enter', target, href })} />}
    </main>
  </div>;
}

interface DirectoryProps {
  session: Session;
  departments: Department[];
  pending: boolean;
  open: (target: PreviewInput, href: string) => void;
}

function Directory({ session, departments, pending, open }: DirectoryProps) {
  const [selected, setSelected] = useState(session.departmentId);
  const [search, setSearch] = useState('');
  const searchInput = useRef<HTMLInputElement>(null);
  const [choices, setChoices] = useState<Partial<Record<Role, string>>>({});
  // The parent renders the empty state instead of mounting this list without departments.
  const department = departments.find(unit => unit.departmentId === selected) ?? departments[0]!;
  const { departmentId } = department;
  const people = useMemo(() => {
    const groups = new Map<Role, Target[]>();
    for (const target of department.targets) {
      const group = groups.get(target.role);
      if (group) group.push(target);
      else groups.set(target.role, [target]);
    }
    return groups;
  }, [department]);
  function selectDepartment(id: string) {
    setSelected(id);
    setChoices({});
  }

  const term = search.trim().toLowerCase();
  const includes = (value: string) => value.toLowerCase().includes(term);
  const alternatives = term ? departments.filter(unit => unit !== department &&
    (includes(unit.departmentName) || includes(unit.code) || unit.targets.some(person => includes(person.displayName)))) : [];
  const showAll = !term || includes(department.departmentName) || includes(department.code);
  const cards = roles.map(({ role, name, keywords, links }) => {
    const targets = people.get(role) ?? [];
    const matches = showAll || keywords.includes(term);
    const names = matches ? undefined : targets.filter(person => includes(person.displayName));
    const entries = matches || names?.length ? links : links.filter(item => item.keywords.includes(term));
    if (!entries.length) return null;
    const options = names?.length ? names : targets;
    const current = session.systemPreview && session.departmentId === departmentId && session.role === role;
    const choice = choices[role] ?? (current && !names?.length ? session.roleOnly ? '' : session.bindingId : undefined);
    const bindingId = choice === '' || (choice && options.some(t => t.bindingId === choice)) ? choice : options[0]?.bindingId;
    const target = bindingId ? { departmentId, role, bindingId } : { departmentId, role };
    return <section key={role} aria-label={name}>
      <PreviewRole role={role} disabled={pending} onClick={() => open(target, '/home')} />
      {options.length ? <label className={styles.person}>预览身份
        <select aria-label={`${name}预览身份`} value={bindingId ?? ''} disabled={pending}
          onChange={event => setChoices({ ...choices, [role]: event.target.value })}>
          <option value="">岗位预览</option>
          {options.map(target => <option key={target.bindingId} value={target.bindingId}>
            {target.displayName}{target.majorName && ` · ${target.majorName}`}
          </option>)}
        </select>
      </label> : <p className={styles.person}>岗位预览 · 暂无可选人员</p>}
      <div className="preview-links">{entries.map(({ path, title }) =>
        <button key={path} type="button" disabled={pending} onClick={() => open(target, path)}>{title}</button>)}</div>
    </section>;
  });

  return <div className={styles.directory} aria-busy={pending}>
    <div className={styles.controls}>
      <label className={styles.department}>查看部门
        <select disabled={pending} value={departmentId} onChange={event => selectDepartment(event.target.value)}>
          {departments.map(unit => <option key={unit.departmentId} value={unit.departmentId}>{unit.departmentName} · {unit.code}</option>)}
        </select>
      </label>
      <div className={styles.search}>
        <img src="/workspace/Search.svg" alt="" width="16" height="16" />
        <input type="search" ref={searchInput} aria-label="搜索角色、姓名或页面" placeholder="搜索部门、角色、姓名或页面" value={search} disabled={pending} onChange={event => setSearch(event.target.value)} />
        {search && <button className="text-action" type="button" disabled={pending} onClick={() => { setSearch(''); searchInput.current?.focus(); }}>清空搜索</button>}
      </div>
    </div>
    {!!alternatives.length && <div className={styles.matches}>其他匹配部门：{alternatives.map(unit =>
      <button className="button outline" key={unit.departmentId} type="button" disabled={pending} onClick={() => selectDepartment(unit.departmentId)}>{unit.departmentName} · {unit.code}</button>)}</div>}
    {cards.some(Boolean) ? <div className="preview-cards">{cards}</div>
      : <Empty title="本部门没有匹配的角色或页面">请切换部门或更换搜索词。</Empty>}
  </div>;
}
