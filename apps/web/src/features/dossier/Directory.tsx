import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { ApiClient, Session } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel } from '../../ui/Business';
import { Empty, Failure, Loading } from '../../ui/Feedback';

const limit = 25;
type Entry = {
  id: string; name?: string; date?: string; schoolMajor?: string; major?: string;
  classType?: string; targetSchool?: string; source?: string; project?: string; tasks?: string[];
};
type Page = { students: Entry[]; next?: string };

async function loadDirectory(api: ApiClient, role: Session['role'], cursor: string | undefined, signal: AbortSignal, q: string): Promise<Page> {
  const options = { params: { query: { cursor, limit } }, signal };
  let entries: Entry[];
  let next: string | undefined;
  switch (role) {
    case 'academic': {
      const page = dataOrThrow(await api.GET('/academic/intakes', options));
      entries = page.items.map(({ studentId, customerName, serviceProfile, deliveryItems }) => ({
        id: studentId, name: customerName, classType: serviceProfile.classType, targetSchool: serviceProfile.targetSchool,
        date: serviceProfile.entryDate, tasks: deliveryItems.map(d => d.content),
      }));
      next = page.nextCursor; break;
    }
    case 'finance': {
      const page = dataOrThrow(await api.GET('/finance/contract-intakes', options));
      entries = page.items.map(i => ({ id: i.studentId, name: i.customerName, schoolMajor: i.schoolMajor, date: i.signedOn, project: i.project, source: i.source }));
      next = page.nextCursor; break;
    }
    case 'advisor': {
      const roster = dataOrThrow(await api.GET('/advising/students', { signal }));
      entries = roster.items.flatMap(i => i.assignedToMe ? [{
        id: i.studentId, name: i.name, schoolMajor: i.schoolMajor, major: i.major, targetSchool: i.targetSchool,
        date: i.entryDate, classType: i.classType, tasks: i.deliveries.map(d => d.content),
      }] : []); break;
    }
    case 'sales': {
      const page = dataOrThrow(await api.GET('/sales/leads', { params: { query: { cursor, limit, status: '已签单' } }, signal }));
      entries = page.items.flatMap(i => i.studentId ? [{
        id: i.studentId, name: i.customerName, schoolMajor: i.schoolMajor, date: i.signedOn, project: i.project, source: i.source,
      }] : []);
      next = page.nextCursor; break;
    }
    case 'director': {
      const page = dataOrThrow(await api.GET('/students', { params: { query: { cursor, limit, q: q || undefined } }, signal }));
      entries = page.items;
      next = page.nextCursor;
      break;
    }
    default: throw new Error('当前身份不能读取学生档案。');
  }
  return { students: entries, next };
}

const sources: Partial<Record<Session['role'], string>> = {
  sales: '按本人已签单线索列出关联学生。', academic: '按本部门的新生交接单列出学生。', finance: '按本部门的合同交接单列出学生。',
  advisor: '仅列出当前职务负责的学生。', director: '按姓名或学生编号查找本部门的学生，查看学习服务和财务摘要。',
};
function KnownStudent() {
  const [id, setId] = useState('');
  const valid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i.test(id);
  return <details className="dossier-by-id">
    <summary>按完整学生编号直接查阅</summary>
    <Panel title="按已知学生编号查阅">
      <label className="biz-field">学生档案编号<input value={id} maxLength={36} autoComplete="off" placeholder="输入交接时取得的完整编号"
        aria-invalid={!!id && !valid} onChange={e => setId(e.target.value.trim())} /></label>
      {valid ? <PageLink to={`/students/${id}/360`}>打开指定档案</PageLink>
        : <p className="biz-note" role="status">{id ? '请输入完整的 36 位学生编号（含连字符）。' : '系统按当前部门和职务核验查阅权限。'}</p>}
    </Panel>
  </details>;
}
function DirectoryTable({ entries, role }: { entries: Entry[]; role: Session['role'] }) {
  const [search, setSearch] = useState('');
  const [subject, setSubject] = useState('');
  const [date, setDate] = useState('');
  const advising = role === 'advisor';
  const teaching = advising || role === 'academic';
  const dateLabel = teaching ? '入学日期' : '签约日期';
  const subjectLabel = advising ? '专业' : teaching ? '班型' : '学生来源';
  const subjects = new Set<string>();
  const keyword = search.trim().toLowerCase();
  // A student can have several scoped plans. Match before grouping so a secondary plan stays searchable.
  const matches = new Map<string, Entry>();
  for (const entry of entries) {
    const value = advising ? entry.major : teaching ? entry.classType : entry.source;
    if (value) subjects.add(value);
    if (subject && subject !== value || date && entry.date !== date) continue;
    if (keyword && ![entry.name, entry.id, entry.schoolMajor, entry.project, entry.targetSchool, entry.major].some(v => v?.toLowerCase().includes(keyword))
      && !entry.tasks?.some(t => t.toLowerCase().includes(keyword))) continue;
    if (!matches.has(entry.id)) matches.set(entry.id, entry);
  }
  return <>
    <div className="biz-toolbar dossier-search">
      <input type="search" aria-label="搜索本页学生" placeholder={teaching ? '搜索学生 / 任务名称' : '搜索学生 / 院校专业'} value={search} onChange={e => setSearch(e.target.value)} />
      <select aria-label={subjectLabel} value={subject} onChange={e => setSubject(e.target.value)}>
        <option value="">{subjectLabel}：全部</option>{Array.from(subjects, v => <option key={v}>{v}</option>)}
      </select>
      <label>{dateLabel}<input type="date" aria-label={dateLabel} value={date} onChange={e => setDate(e.target.value)} /></label>
      {(date || subject || search) && <button className="text-action" type="button" onClick={() => { setDate(''); setSearch(''); setSubject(''); }}>清空筛选</button>}
      <span aria-live="polite">本页 {matches.size} 名学生</span>
    </div>
    {matches.size ? <div className="table-scroll" tabIndex={0} role="region" aria-label="学生档案列表"><table>
      <thead><tr><th>学生</th>
        {teaching ? <>{advising && <><th>院校专业</th><th>专业</th></>}<th>班型</th><th>目标院校</th></>
          : <><th>院校专业</th><th>项目</th><th>学生来源</th></>}
        <th>{dateLabel}</th><th>操作</th>
      </tr></thead>
      <tbody>{Array.from(matches.values(), s => <tr key={s.id}>
        <td>{s.name ? <details className="dossier-id"><summary>{s.name}</summary>学生编号：{s.id}</details> : s.id}</td>
        {teaching ? <>{advising && <><td>{s.schoolMajor || '—'}</td><td>{s.major || '—'}</td></>}<td>{s.classType || '—'}</td><td>{s.targetSchool || '—'}</td></>
          : <><td>{s.schoolMajor || '—'}</td><td>{s.project || '—'}</td><td>{s.source || '—'}</td></>}
        <td>{s.date || '—'}</td><td><PageLink className="text-action" to={`/students/${s.id}/360`}>查看档案</PageLink></td>
      </tr>)}</tbody>
    </table></div> : <Empty title="本页没有匹配的学生">请调整筛选条件或切换记录页。</Empty>}
  </>;
}

function DirectorTable({ entries }: { entries: Entry[] }) {
  return <div className="table-scroll" tabIndex={0} role="region" aria-label="学生档案列表"><table>
    <thead><tr><th>学生</th><th>签约院校专业</th><th>班型</th><th>目标院校</th><th>操作</th></tr></thead>
    <tbody>{entries.map(s => <tr key={s.id}>
      <td><details className="dossier-id"><summary>{s.name}</summary>学生编号：{s.id}</details></td>
      <td>{s.schoolMajor || '—'}</td><td>{s.classType || '—'}</td><td>{s.targetSchool || '—'}</td>
      <td><PageLink className="text-action" to={`/students/${s.id}/360`}>查看档案</PageLink></td>
    </tr>)}</tbody>
  </table></div>;
}

export function Directory() {
  const { api, session } = useWorkspace();
  const director = session.role === 'director';
  const [draft, setDraft] = useState('');
  const [q, setQuery] = useState('');
  const [cursor, setCursor] = useState<string>();
  const query = useQuery({ queryKey: ['portal', 'student-directory', session.bindingId, cursor, q],
    queryFn: ({ signal }) => loadDirectory(api, session.role, cursor, signal, q), staleTime: 0, gcTime: 0, refetchOnWindowFocus: true });
  return <div className="biz-page dossier-directory">
    <div className="page-heading"><PageTitle title="学生 360 档案">{sources[session.role]}</PageTitle>
      {director && <KnownStudent />}
    </div>
    <section className="panel dossier-list" aria-label="学生档案目录">
      {director && <form className="biz-toolbar dossier-search" role="search" onSubmit={e => {
        e.preventDefault(); setCursor(undefined); setQuery(draft.trim());
      }}>
        <input type="search" aria-label="搜索本部门学生" placeholder="输入学生姓名或编号" maxLength={128} autoComplete="off" value={draft} onChange={e => setDraft(e.target.value)} />
        <button type="submit" className="biz-primary">查询学生</button>
        {(draft || q) && <button type="button" className="text-action" onClick={() => { setDraft(''); setQuery(''); setCursor(undefined); }}>清空筛选</button>}
        {query.isSuccess && !query.isFetching && <span aria-live="polite">本页 {query.data.students.length} 名学生</span>}
      </form>}
      {query.isError ? <Failure error={query.error} retry={() => void query.refetch()} /> : query.isPending || query.isFetching ? <Loading>正在核对当前名单…</Loading> : <>
        {query.data.students.length ? director ? <DirectorTable entries={query.data.students} /> : <DirectoryTable entries={query.data.students} role={session.role} />
          : director ? <Empty title="没有匹配的本部门学生">请核对学生姓名或编号。</Empty>
          : <Empty title="本页没有关联学生">仅展示实际业务记录中的学生编号。{query.data.next && '可继续查看下一页。'}</Empty>}
        <Pager cursor={cursor} next={query.data.next} onChange={setCursor} />
      </>}
    </section>
  </div>;
}
