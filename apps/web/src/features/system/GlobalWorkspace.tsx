import { Link, useRouter } from '@tanstack/react-router';
import type { Session } from '@yanmingtong/api-client';
import { useMemo, useRef, useState } from 'react';
import { roleLabel } from '../../lib/roles';
import { enterSystemPreview, leaveSystemPreview, logout } from '../../lib/session';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { pages, type Role } from '../portal/catalog';
import { entriesFor } from '../portal/PortalLayout';
import PreviewRole, { previewRoles } from '../portal/PreviewRole';
import SystemHeader from './SystemHeader';
import { currentKey, matchesPerson, personLabel, previewInput, targetKey, usePreviewDirectory, type Department, type PreviewInput, type Target } from './previewDirectory';
import styles from './GlobalWorkspace.module.css';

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
  const scoped = session.departmentAdmin || session.departmentPreview;
  const back = scoped ? '返回部门管理' : '返回系统管理';
  const { departments, loadError, retry } = usePreviewDirectory(session);
  const [action, setAction] = useState<Action['kind']>();
  const [error, setError] = useState<unknown>();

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
        ? <button type="button" className="header-action" onClick={() => run({ kind: 'return' })}>{back}</button>
        : <Link className="header-action" to="/system">{back}</Link>}
    </SystemHeader>
    <main id="system-main" className="workspace-main" tabIndex={-1}>
      <div className="preview-title"><h1>{scoped ? '部门岗位预览' : '全局工作台'}</h1><span>只读预览</span></div>
      <p className="preview-note">选择姓名后，点击角色或页面进入。{scoped ? '仅可查看本部门，不能代办业务。' : '选择其他部门的人员会同步切换部门。'}未绑定账号的学生也能预览；「岗位预览」不显示个人记录。</p>
      {error != null && <Failure error={error} />}
      {action === 'enter' && <Loading>正在切换预览身份…</Loading>}
      {action === 'return' && <Loading>正在返回系统管理…</Loading>}
      {loadError != null ? <Failure error={loadError} retry={retry} />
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
  const [selected, setSelected] = useState(() => {
    const home = departments.find(d => d.departmentId === session.departmentId);
    if (session.systemPreview || home?.targets.length) return session.departmentId;
    // A bootstrap administrator usually belongs to an empty administrative department.
    const populated = departments.find(d => d.targets.some(t => t.role === 'student')) ?? departments.find(d => d.targets.length);
    return populated?.departmentId ?? session.departmentId;
  });
  const [search, setSearch] = useState('');
  const searchInput = useRef<HTMLInputElement>(null);
  const [choices, setChoices] = useState<Partial<Record<Role, string>>>({});
  // The parent renders the empty state instead of mounting this list without departments.
  const department = departments.find(unit => unit.departmentId === selected) ?? departments[0]!;
  const { departmentId } = department;
  const people = useMemo(() => {
    const groups = new Map<Role, Map<Department, Target[]>>();
    for (const unit of departments) {
      for (const person of unit.targets) {
        let units = groups.get(person.role);
        if (!units) groups.set(person.role, units = new Map());
        const group = units.get(unit);
        if (group) group.push(person);
        else units.set(unit, [person]);
      }
    }
    return groups;
  }, [departments]);
  function selectDepartment(id: string) {
    setSelected(id);
    setChoices({});
  }

  const term = search.trim().toLowerCase();
  const includes = (value: string) => value.toLowerCase().includes(term);
  const alternatives = term ? departments.filter(unit => unit !== department &&
    (includes(unit.departmentName) || includes(unit.code) || unit.targets.some(person => matchesPerson(person, term)))) : [];
  const showAll = !term || includes(department.departmentName) || includes(department.code);
  const cards = roles.map(({ role, name, keywords, links }) => {
    const units = people.get(role);
    const targets = units?.get(department) ?? [];
    const matches = showAll || keywords.includes(term);
    const names = matches ? undefined : targets.filter(person => matchesPerson(person, term));
    const entries = matches || names?.length ? links : links.filter(item => item.keywords.includes(term));
    if (!entries.length) return null;
    const options = names?.length ? names : targets;
    const current = session.systemPreview && session.departmentId === departmentId && session.role === role;
    const choice = choices[role] ?? (current && !names?.length ? currentKey(session) : undefined);
    const person = choice === '' ? undefined : options.find(t => targetKey(t) === choice) ?? options[0];
    const target = previewInput(departmentId, role, person);
    const option = (t: Target) => <option key={targetKey(t)} value={targetKey(t)}>{personLabel(t)}</option>;
    return <section key={role} aria-label={name}>
      <PreviewRole role={role} disabled={pending} onClick={() => open(target, '/home')} />
      {units ? <label className={styles.person}>预览身份
        <select aria-label={`${name}预览身份`} value={person ? targetKey(person) : ''} disabled={pending}
          onChange={event => {
            const value = event.target.value;
            const group = event.target.selectedOptions[0]?.parentElement;
            const next = group?.dataset.department;
            if (next) {
              setSelected(next);
              setSearch('');
              setChoices({ [role]: value });
            } else setChoices({ ...choices, [role]: value });
          }}>
          <option value="">{options.length ? '岗位预览（不选个人）' : '本部门无人 · 可选其他部门'}</option>
          {options.map(option)}
          {!names?.length && Array.from(units, ([unit, group]) => unit !== department &&
            <optgroup key={unit.departmentId} data-department={unit.departmentId} label={`切换至${unit.departmentName} · ${unit.code}`}>{group.map(option)}</optgroup>)}
        </select>
      </label> : <p className={styles.person}>{role === 'student' ? '暂无可预览的学生，请核对学生档案' : session.departmentAdmin || session.departmentPreview ? '岗位预览 · 本部门暂无该岗位人员' : '岗位预览 · 各部门暂无该岗位人员'}</p>}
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
        <input type="search" ref={searchInput} aria-label="搜索部门、角色、姓名、学号或页面" placeholder="搜索部门、角色、姓名、学号或页面" value={search} disabled={pending} onChange={event => { setSearch(event.target.value); setChoices({}); }} />
        {search && <button className="text-action" type="button" disabled={pending} onClick={() => { setSearch(''); searchInput.current?.focus(); }}>清空搜索</button>}
      </div>
    </div>
    {!!alternatives.length && <div className={styles.matches}>其他匹配部门：{alternatives.map(unit =>
      <button className="button outline" key={unit.departmentId} type="button" disabled={pending} onClick={() => selectDepartment(unit.departmentId)}>{unit.departmentName} · {unit.code}</button>)}</div>}
    {cards.some(Boolean) ? <div className="preview-cards">{cards}</div>
      : <Empty title="本部门没有匹配的角色或页面">请切换部门或更换搜索词。</Empty>}
  </div>;
}
