import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Panel } from '../../ui/Business';
import { Metrics } from '../../ui/Design';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { artifact, listCases, names, paths, patentTypes, routes, statuses, type CaseView, type Competition, type Kind, type Patent, type Row, type Staff } from './model';

const filters = { all: '全部', pending: '待交付', completed: '已完成', near: '临近期限', overdue: '已逾期' };
type Filter = keyof typeof filters;

type Preview = (view: CaseView) => ReactNode;
const pageSize = 6;

function CaseRow({ row, kind, preview }: { row: Row; kind: Kind; preview: Preview }) {
  const { api, session } = useWorkspace();
  const { delivery: d, studentName, teacherName } = row;
  const ref = useRef<HTMLElement>(null);
  const [visible, setVisible] = useState(false);
  const [open, setOpen] = useState(false);
  // The overview has no case facts. Fetch only rows in view, never a full roster of individual cases.
  useEffect(() => {
    const observer = new IntersectionObserver(entries => setVisible(!!entries[0]?.isIntersecting));
    observer.observe(ref.current!);
    return () => observer.disconnect();
  }, []);
  const result = useQuery({
    queryKey: ['portal', 'cases', session.bindingId, 'summary', kind, d.id], enabled: visible, retry: false, gcTime: 0,
    queryFn: async ({ signal }) => {
      const options = { params: { path: { id: d.id } }, signal };
      const response = kind === 'competition' ? await api.GET('/competitions/{id}', options) : await api.GET('/patents/{id}', options);
      // Only the detail route revalidates an empty or inaccessible case before allowing first registration.
      if (response.response.status === 404 && response.error?.code === 'not_found') return null;
      return dataOrThrow<Competition | Patent>(response);
    },
  });
  const record = result.isError ? null : result.data;
  const link = record?.resultUrl && artifact(record.resultUrl);
  const teacher = session.role === 'teacher';
  const classType = d.classType || record?.classType;
  return <article ref={ref} className="case-row" role="row">
    <div role="cell" data-label="学生 / 班型">
      <strong>{studentName || record?.studentName || '未登记'}</strong>{(classType || teacher) && <> · {classType || '未填写'}</>}
      {teacher && <small>学生档案编号：{d.studentId}</small>}
    </div>
    <div role="cell" data-label={`${names[kind]}名称`}><h3>{d.content}</h3>{d.target && <small>合同目标：{d.target}</small>}</div>
    <div role="cell" data-label="负责老师">{teacherName || (d.teacherId === session.userId ? session.displayName : d.teacherId) || '未分配'}</div>
    <div role="cell" data-label="交付 DDL">{d.deadline || '未设置'}{d.alert && <small className="badge" data-tone={d.alert === 'overdue' ? 'red' : 'amber'}>{d.alert === 'overdue' ? '已逾期' : d.alert === 'near' ? '临近期限' : d.alert}</small>}</div>
    <div role="cell" data-label="交付状态">{d.status === 'open' ? '进行中' : d.status || '未登记'}</div>
    <div role="cell" data-label={kind === 'competition' ? '报名 / 获奖' : '类型 / 进展'}>
      {result.isError ? <button type="button" className="text-action" onClick={() => void result.refetch()}>重试读取</button>
        : !record ? (result.isFetching ? '读取中…' : '—') : 'authors' in record ? <>{record.registration}<small>{record.award}</small></>
        : <>{patentTypes[record.patentType]} · {paths[record.path]}<small>{statuses[record.status]}</small></>}
    </div>
    <div role="cell" data-label="完成进度">{record ? <>{record.percent}%<progress aria-label={`${d.content}完成进度`} value={record.percent} max={100} /></> : '—'}</div>
    <div role="cell" data-label="操作"><PageLink className="text-action" to={`${routes[kind]}/${encodeURIComponent(d.id)}`}>查看{names[kind]}详情</PageLink>
      {record && <button type="button" aria-haspopup="dialog" className="text-action" onClick={() => setOpen(true)}>查看进度</button>}
      {link && <a href={link} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">成果链接</a>}
      {record && open && <dialog ref={el => { if (el && !el.open) el.showModal(); }} className="case-preview" aria-label={`${names[kind]}交付进度`} onClose={() => setOpen(false)}>
        <form method="dialog"><button type="submit" className="text-action">关闭</button></form>
        {preview({ delivery: d, record })}
      </dialog>}
    </div>
  </article>;
}

type ListProps = { kind: Kind; role: Staff; preview: Preview };
function Results({ rows, kind, role, preview }: ListProps & { rows: Row[] }) {
  const [search, setSearch] = useState('');
  const [status, setStatus] = useState('');
  const [teacher, setTeacher] = useState('');
  const [page, setPage] = useState(0);
  const [filter, setFilter] = useState<Filter>('all');
  const name = names[kind];
  const counts = { all: rows.length, pending: 0, completed: 0, near: 0, overdue: 0 };
  const states = new Set<string>();
  const teachers = new Map<string, string>();
  const keyword = search.trim().toLowerCase();
  const found = rows.filter(({ delivery: d, studentName, pending, teacherName }) => {
    counts[pending ? 'pending' : 'completed']++;
    if (d.status) states.add(d.status);
    if (role === 'academic' && d.teacherId) teachers.set(d.teacherId, teacherName || d.teacherId);
    if (d.alert === 'near' || d.alert === 'overdue') counts[d.alert]++;
    if (filter === 'pending' && !pending || filter === 'completed' && pending) return false;
    if ((filter === 'near' || filter === 'overdue') && filter !== d.alert) return false;
    if ((status && status !== d.status) || (teacher && teacher !== d.teacherId)) return false;
    return !keyword || [studentName, d.studentId, d.classType, d.content, teacherName].some(v => v?.toLowerCase().includes(keyword));
  });
  const tabs: Filter[] = role === 'academic' ? ['all', 'pending', 'completed', 'near', 'overdue'] : ['all', 'pending', 'near', 'overdue'];
  const pages = Math.ceil(found.length / pageSize);
  const current = Math.max(0, Math.min(pages - 1, page));
  function clear() { setSearch(''); setStatus(''); setTeacher(''); setFilter('all'); setPage(0); }
  return <>
    <Metrics items={[
      { label: `在管${name}`, value: counts.all, note: role === 'academic' ? '本部门交付' : '分配给我' },
      { label: '待交付', value: counts.pending, note: '跟进中' },
      { label: '临近交付 DDL', value: counts.near, note: '按当前部门规则' },
      { label: '已逾期', value: counts.overdue, note: '需及时跟进' },
    ]}/>
    <div className="biz-toolbar case-filters">
      <div role="group" aria-label="交付筛选">{tabs.map(key => <button key={key} type="button" aria-pressed={filter === key} onClick={() => { setFilter(key); setPage(0); }}>{filters[key]}{key === 'all' && name} {counts[key]}</button>)}</div>
      <input type="search" aria-label={`搜索学生或${name}名称`} placeholder={`搜索学生 / ${name}名称`} value={search} onChange={e => { setSearch(e.target.value); setPage(0); }} />
      <select aria-label="交付状态" value={status} onChange={e => { setStatus(e.target.value); setPage(0); }}>
        <option value="">交付状态：全部</option>{Array.from(states, s => <option key={s} value={s}>{s === 'open' ? '进行中' : s}</option>)}
      </select>
      {role === 'academic' && <select aria-label="负责老师" value={teacher} onChange={e => { setTeacher(e.target.value); setPage(0); }}>
        <option value="">老师：全部</option>{Array.from(teachers, ([id, title]) => <option key={id} value={id}>{title}</option>)}
      </select>}
      <button type="button" disabled={!status && !teacher && !keyword && filter === 'all'} onClick={clear}>重置</button>
    </div>
    <Panel title={`${name}交付列表`} actions={<span className="case-version">共 {found.length} 项</span>}>
      {found.length ? <div role="table" aria-label={`${name}交付列表`}>
        <div className="case-row case-columns" role="row">{['学生 / 班型', `${name}名称`, '负责老师', '交付 DDL', '交付状态', kind === 'competition' ? '报名 / 获奖' : '类型 / 进展', '完成进度', '操作'].map(t => <div key={t} role="columnheader">{t}</div>)}</div>
        {found.slice(current * pageSize, (current + 1) * pageSize).map(row => <CaseRow key={row.delivery.id} row={row} kind={kind} preview={preview} />)}
      </div> : !rows.length ? <Empty title={`暂无${name}交付`}>当前授权范围内没有此类交付。</Empty> : <Empty title="没有匹配的交付"><button className="text-action" onClick={clear}>清空筛选</button></Empty>}
      {pages > 1 && <nav className="pager" aria-label="成果分页">
        <button type="button" disabled={!current} onClick={() => setPage(current - 1)}>上一页</button>
        <span className="badge" data-tone="blue">{current + 1} / {pages}</span>
        <button type="button" disabled={current + 1 >= pages} onClick={() => setPage(current + 1)}>下一页</button>
      </nav>}
    </Panel>
  </>;
}

export function CaseList({ role, kind, preview }: ListProps) {
  const { api, session } = useWorkspace();
  const q = useQuery({ queryKey: ['portal', 'cases', session.bindingId, role, kind], queryFn: ({ signal }) => listCases(api, role, kind, signal), gcTime: 0, refetchOnMount: 'always' });
  return <section className="biz-page case-list"><PageTitle title={`${names[kind]}成果管理`}>{kind === 'competition' ? '集中跟进竞赛交付，让每一份成果都有迹可循。' : '从申请到授权，清晰追踪每一项知识产权交付。'}</PageTitle>
    {q.isError ? <Failure error={q.error} retry={() => void q.refetch()}/> : !q.isFetchedAfterMount || !q.data ? <Loading/> : <Results rows={q.data} role={role} kind={kind} preview={preview} />}
  </section>;
}
