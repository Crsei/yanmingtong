import { useId, useState } from 'react';
import { useLocation } from '@tanstack/react-router';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { PageLink, PageTitle, Pager, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { When } from '../dossier/Records';
import { PageRows, useOverview as useTeaching, useRoster } from '../teaching/common';
import { AcademicDialog } from './AcademicDialog';
import { DeliveryLink, Facts, Field, StudentLink, ids, kinds, ticketPath, useIntakes, useKey, useLearning, useOverview, useSave, uuid, type S } from './shared';
import '../teaching/teaching.css';
import './reports.css';
import './tickets.css';

type Student = { id: string; name: string };
type Task = Pick<S['B5PTask'], 'id' | 'content' | 'deadline' | 'teacherId'>;
type StudentSelection = { student: Student; students: Map<string, string>; select: (id: string) => void };
type Issue = S['B3Ticket'] & { student?: Student };
const day = new Intl.DateTimeFormat('sv-SE', { year: 'numeric', month: '2-digit', day: '2-digit' });

function useTicket(id: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...useKey(), 'ticket', id], enabled: !!id,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/tickets/{id}', { params: ids(id), signal })) });
}

function Compose({ student, students, select, tasks, teachers }: StudentSelection & {
  tasks: Task[]; teachers?: Map<string, string>;
}) {
  const { api, session } = useWorkspace();
  const sources = useId();
  const director = session.role === 'director';
  const [deadline, setDeadline] = useState('');
  const [deliveryIds, setIds] = useState<string[]>([]);
  const [source, setSource] = useState('');
  const [content, setContent] = useState('');
  const [modal, setModal] = useState(false);
  const assigned = tasks.filter(t => t.teacherId);
  const valid = deliveryIds.length > 0 && deliveryIds.every(id => assigned.some(t => t.id === id));
  const save = useSave(async () => dataOrThrow(await api.POST('/tickets', {
    body: { studentId: student.id, source: source.trim(), content: content.trim(), deliveryIds, deadline: deadline || undefined },
  })));
  function reset() {
    setIds([]); setSource(''); setContent(''); setDeadline(''); setModal(false); save.reset();
  }
  const form = save.data ? <div role="status" className="ticket-receipt">
    <Notice tone="success">已提交问题 · <PageLink to={ticketPath(save.data.id)}>查看工单 {save.data.id.slice(0, 8)}</PageLink></Notice>
    <button type="button" className="button outline" onClick={reset}>继续发起</button>
  </div> : <form onSubmit={event => { event.preventDefault(); if (valid && source.trim() && content.trim()) save.submit(); }}>
    <fieldset className="ticket-draft" disabled={save.isPending}>
      <div className="ticket-fields">
        <Field label="问题来源"><input list={sources} required maxLength={2048} value={source} placeholder="学生 / 家长 / 学管 / 教务" onChange={e => setSource(e.target.value)} /></Field>
        <datalist id={sources}>{['学生','家长','学管','教务'].map(s => <option value={s} key={s} />)}</datalist>
        <StudentPicker student={student} students={students} select={id => { setIds([]); select(id); }} />
        <fieldset className="ticket-assignments"><legend>{director ? '@ 处理老师 · 关联交付' : '关联交付 · 通知任课老师'}</legend>
          <div>{assigned.length ? assigned.map(t => <label key={t.id}>
            <input type="checkbox" checked={deliveryIds.includes(t.id)} disabled={!deliveryIds.includes(t.id) && deliveryIds.length >= 32}
              onChange={e => setIds(e.target.checked ? [...deliveryIds, t.id] : deliveryIds.filter(id => id !== t.id))} />
            <span>{teachers?.get(t.id) && `@${teachers.get(t.id)} · `}{t.content}{t.deadline && ` · ${t.deadline}`}</span>
          </label>) : <p>{student.id ? '暂无已指派老师的交付，请切换学生或先完成分配。' : '请选择关联学生'}</p>}</div>
        </fieldset>
        {director && <Field label="处理 DDL"><input type="date" value={deadline} onChange={e => setDeadline(e.target.value)} /></Field>}
      </div>
      <Field label="问题说明"><textarea required rows={3} maxLength={2048} value={content} placeholder="描述问题背景与诉求，提交后将通知所选交付的任课老师" onChange={e => setContent(e.target.value)} /></Field>
      <div className="ticket-footer"><span>仅内部协同，学生及家长不可见{deliveryIds.length > 0 && ` · 已选 ${deliveryIds.length} / 32 项`}</span>
        <button type="button" className="button outline" disabled={save.blocked} onClick={reset}>取消</button>
        <button className="biz-primary" disabled={save.blocked || !valid || !content.trim() || !source.trim()}>提交问题</button>
      </div>
    </fieldset>{save.notice}
  </form>;
  return <section className="panel ticket-compose" aria-label="新建问题" id="ticket-compose">
    <div className="panel-heading"><h2>新建问题</h2>
      {session.role === 'advisor' ? <button className="text-action" type="button" disabled={save.blocked} onClick={() => setModal(true)}>发起问题</button>
        : <small>填写后提交，自动生成编号</small>}
    </div>
    {modal ? <AcademicDialog title="发起问题" pending={save.isPending} close={() => setModal(false)}>{form}</AcademicDialog> : form}
  </section>;
}

function History({ student, tickets, tasks }: { student: Student; tickets: S['B5PTicket'][]; tasks: Task[] }) {
  const [search, setSearch] = useState('');
  const [state, setState] = useState('');
  const [date, setDate] = useState('');
  const [selected, setSelected] = useState('');
  const term = search.trim().toLowerCase();
  const closed = tickets.filter(t => t.closedAt).length;
  const matches = tickets.filter(t => (!state || (state === 'closed') === !!t.closedAt)
    && (!date || day.format(new Date(t.createdAt)) === date)
    && (!term || t.content.toLowerCase().includes(term) || t.id.includes(term))).reverse();
  return <section className="panel academic-ticket-list" aria-label="学生工单记录" id="ticket-history">
    <div className="biz-tabs">{Object.entries({ '': `全部 ${tickets.length}`, open: `处理中 ${tickets.length - closed}`, closed: `已关闭 ${closed}` }).map(([key, label]) =>
      <button type="button" key={key} aria-pressed={state === key} onClick={() => setState(key)}>{label}</button>)}</div>
    <div className="biz-toolbar academic-filters">
      <Field label="搜索工单"><input type="search" placeholder="搜索说明 / 工单编号" value={search} onChange={e => setSearch(e.target.value)} /></Field>
      <Field label="提出日期"><input type="date" value={date} onChange={e => setDate(e.target.value)} /></Field>
      <button type="button" className="text-action" disabled={!search && !state && !date} onClick={() => { setSearch(''); setState(''); setDate(''); }}>重置</button>
    </div>
    {matches.length ? <PageRows key={`${state}/${date}/${term}`} items={matches} unit="条问题" size={5}>{rows => <div className="table-scroll academic-table"><table>
      <thead><tr><th>说明</th><th>关联学生</th><th>提出时间</th><th>关闭时间</th><th>状态</th><th>操作</th></tr></thead>
      <tbody>{rows.map(t => <tr key={t.id} data-selected={selected === t.id}>
        <td><PageLink to={ticketPath(t.id)}>{t.content}</PageLink></td><td data-label="关联学生">{student.name}</td>
        <td data-label="提出时间"><When value={t.createdAt} /></td>
        <td data-label="关闭时间">{t.closedAt ? <When value={t.closedAt} /> : '—'}</td>
        <td data-label="状态"><span className="badge" data-tone={t.closedAt ? 'green' : 'blue'}>{t.closedAt ? '已关闭' : '处理中'}</span></td>
        <td><button type="button" className="text-action" onClick={() => setSelected(t.id)}>查看</button></td>
      </tr>)}</tbody>
    </table></div>}</PageRows> : tickets.length ? <Empty title="没有匹配的工单">请调整关键词、日期或工单状态。</Empty>
      : <Empty title="此学生暂无工单">在上方选择已指派老师的交付即可发起协同。</Empty>}
    {selected && <Ticket id={selected} close={() => setSelected('')} student={student} tasks={tasks} />}
  </section>;
}

function StudentPicker({ student, students, select }: StudentSelection) {
  const [search, setSearch] = useState('');
  const term = search.trim().toLowerCase();
  const options = [...students].filter(([id, name]) => id !== student.id && (!term || id.includes(term) || name.toLowerCase().includes(term)));
  return <div className="ticket-picker">
    <span>关联学生</span><div className="ticket-student">
      {students.size > 6 && <input aria-label="查找本页学生" type="search" placeholder="姓名 / 编号" value={search} onChange={e => setSearch(e.target.value)} />}
      <select required aria-label="关联学生" value={student.id} onChange={e => { select(e.target.value); setSearch(''); }}>
        <option value={student.id}>{student.id ? `${student.name} · ${student.id.slice(0,8)}` : '选择学生'}</option>
        {options.map(([id, name]) => <option value={id} key={id}>{name} · {id.slice(0,8)}</option>)}
      </select>
    </div>
    {term && !options.length && <small>本页没有其他匹配的学生。</small>}
  </div>;
}

function StudentTickets({ student, students, select, teachers }: StudentSelection & { teachers?: Map<string, string> }) {
  const q = useLearning(student.id);
  return <div className="ticket-workbench"><QueryState query={q}>{({ tickets, tasks }) => <>
    <Compose student={student} tasks={tasks} teachers={teachers} students={students} select={select} />
    <History student={student} tickets={tickets} tasks={tasks} />
  </>}</QueryState></div>;
}

function AcademicTickets({ initial }: { initial: string }) {
  const { api } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [chosen, choose] = useState(initial);
  const intakes = useIntakes(cursor);
  const overview = useOverview();
  const students = new Map(intakes.data?.items.map(i => [i.studentId, i.customerName]));
  const teachers = new Map<string, string>();
  for (const {delivery, teacherName} of overview.data?.items ?? []) if (teacherName) teachers.set(delivery.id, teacherName);
  const id = chosen || intakes.data?.items[0]?.studentId || '';
  const profile = useQuery({ queryKey: [...useKey(), 'profile', id], enabled: intakes.isSuccess && !!id && !students.has(id),
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/students/{id}/profile', { params: ids(id), signal })) });
  const desk = (name: string) => <StudentTickets key={id} student={{ id, name }} students={students} select={choose} teachers={teachers} />;
  const name = students.get(id);
  return <QueryState query={intakes}>{p => <>
    <Pager cursor={cursor} next={p.nextCursor} onChange={next => { setCursor(next); choose(''); }} />
    {!id ? <Empty title="暂无交接学生">接收新生后，可在这里发起问题。</Empty> : name !== undefined ? desk(name)
      : <QueryState query={profile}>{v => desk(v.name)}</QueryState>}
  </>}</QueryState>;
}

function DirectorTickets({ initial }: { initial: string }) {
  const { api } = useWorkspace();
  const [chosen, choose] = useState(initial);
  const desk = useQuery({ queryKey: [...useKey(), 'department-tickets'],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/tickets', { signal })) });
  return <QueryState query={desk}>{({ tasks, items }) => {
    const students = new Map(tasks.map(d => [d.studentId, d.studentName]));
    const id = students.has(chosen) ? chosen : '';
    const assigned = tasks.filter(d => d.studentId === id);
    return <div className="ticket-workbench director-tickets">
      {students.size ? <Compose student={{ id, name: students.get(id) ?? '' }} students={students} select={choose}
        tasks={assigned} teachers={new Map(assigned.map(d => [d.id, d.teacherName]))} /> :
        <section className="panel"><Empty title="暂无可关联的交付">本部门学生有有效任课老师后即可发起问题。</Empty></section>}
      <DepartmentHistory tickets={items} />
    </div>;
  }}</QueryState>;
}

const emptyFilters = { state: '', search: '', source: '', teacher: '', kind: '', from: '', through: '' };

function DepartmentHistory({ tickets }: { tickets: S['B2Ticket'][] }) {
  const [filters, setFilters] = useState(emptyFilters);
  const [selected, select] = useState('');
  const { state, search, source, teacher, kind, from, through } = filters;
  const change = (key: keyof typeof filters, value: string) => setFilters({ ...filters, [key]: value });
  const teachers = new Map<string, string>();
  const sources = new Set<string>();
  for (const t of tickets) {
    sources.add(t.source);
    for (const m of t.mentions) if (m.teacherName) teachers.set(m.teacherBindingId, m.teacherName);
  }
  const term = search.trim().toLowerCase();
  const closed = tickets.filter(t => t.closedAt).length;
  const matches = tickets.filter(t => (!state || (state === 'closed') === !!t.closedAt)
    && (!source || source === t.source)
    && (!from || t.deadline && t.deadline >= from) && (!through || t.deadline && t.deadline <= through)
    && (!term || `${t.studentName} ${t.content} ${t.id}`.toLowerCase().includes(term))
    && t.mentions.some(m => (!teacher || teacher === m.teacherBindingId) && (!kind || kind === m.kind)));
  return <section className="panel academic-ticket-list" aria-label="部门工单记录" id="ticket-history">
    <div className="biz-tabs">{Object.entries({ '': `全部 ${tickets.length}`, open: `处理中 ${tickets.length - closed}`, closed: `已关闭 ${closed}` }).map(([key, label]) =>
      <button type="button" key={key} aria-pressed={state === key} onClick={() => change('state', key)}>{label}</button>)}</div>
    <div className="biz-toolbar academic-filters">
      <Field label="搜索工单"><input type="search" placeholder="搜索说明 / 学生" value={search} onChange={e => change('search', e.target.value)} /></Field>
      <Field label="筛选来源"><select value={source} onChange={e => change('source', e.target.value)}>
        <option value="">来源</option>{[...sources].map(s => <option key={s}>{s}</option>)}
      </select></Field>
      <Field label="交付类型"><select value={kind} onChange={e => change('kind', e.target.value)}>
        <option value="">交付类型</option>{Object.entries(kinds).map(([k, label]) => <option key={k} value={k}>{label}</option>)}
      </select></Field>
      <Field label="处理老师"><select value={teacher} onChange={e => change('teacher', e.target.value)}>
        <option value="">处理老师</option>{[...teachers].map(([id, name]) => <option key={id} value={id}>{name}</option>)}
      </select></Field>
      <div className="ticket-dates">DDL
        <Field label="处理期限起"><input type="date" value={from} max={through} onChange={e => change('from', e.target.value)} /></Field>至
        <Field label="处理期限止"><input type="date" value={through} min={from} onChange={e => change('through', e.target.value)} /></Field>
      </div>
      <button className="text-action" type="button" onClick={() => setFilters(emptyFilters)}>重置</button>
    </div>
    {matches.length ? <PageRows key={JSON.stringify(filters)} items={matches} unit="条问题" size={5}>{rows =>
      <div className="table-scroll academic-table"><table>
        <thead><tr><th>来源 / 类型</th><th>学生 / 说明</th><th>提出时间</th><th>处理老师 / DDL</th><th>状态</th><th>操作</th></tr></thead>
        <tbody>{rows.map(t => <tr key={t.id} data-selected={selected === t.id}>
          <td data-label="来源 / 类型"><span>{t.source} · {[...new Set(t.mentions.map(m => m.kind && kinds[m.kind]))].join('、')}</span></td>
          <td data-label="学生 / 说明"><PageLink to={ticketPath(t.id)}>{t.studentName} · {t.content}</PageLink></td>
          <td data-label="提出时间"><When value={t.createdAt} /></td>
          <td data-label="处理老师 / DDL">{[...new Set(t.mentions.map(m => m.teacherName))].join('、')} / {t.deadline ?? '未设'}</td>
          <td data-label="状态"><span className="badge" data-tone={t.closedAt ? 'green' : 'blue'}>{t.closedAt ? '已关闭' : '处理中'}</span></td>
          <td><button type="button" className="text-action" onClick={() => select(t.id)}>查看</button></td>
        </tr>)}</tbody>
      </table></div>}
    </PageRows> : tickets.length ? <Empty title="没有匹配的工单">请调整筛选条件或重置。</Empty> :
      <Empty title="暂无部门工单">本部门教务、学管和负责人提出的问题将在这里显示。</Empty>}
    {selected && <Ticket id={selected} close={() => select('')} />}
  </section>;
}

function IssueList({ items, assigned }: { items: Issue[]; assigned?: S['B3Delivery'][] }) {
  const [term, setTerm] = useState('');
  const [selected, setSelected] = useState('');
  const search = term.trim().toLowerCase();
  const visible = search ? items.filter(t => `${t.student?.name ?? ''} ${t.content}`.toLowerCase().includes(search)) : items;
  const active = visible.find(t => t.id === selected) ?? visible[0];
  const detail = useTicket(active?.id ?? '');
  return <div className="inbox-columns inbox-collaboration">
    <section className="panel inbox-list" aria-label="协同工单列表">
      <input type="search" aria-label="搜索协同问题" placeholder={assigned ? '搜索协同问题' : '搜索学生 / 协同问题'} value={term} onChange={e => setTerm(e.target.value)} />
      <div className="issue-summary"><strong>{assigned ? '提及我的问题' : '名下学生问题'}</strong><span>处理中 {visible.length}</span></div>
      <div className="issue-choices">{visible.map(item => <button key={item.id} type="button" aria-pressed={active?.id === item.id} onClick={() => setSelected(item.id)}>
        <span className="portal-avatar" aria-hidden="true">{item.student?.name.slice(-2) || '协同'}</span>
        <span><strong>{item.student?.name || '提及我的工单'}</strong><small>{item.content}</small></span>
      </button>)}</div>
      {!visible.length && <p className="biz-note">{search ? '没有匹配的工单。' : '暂无协同消息。'}</p>}
    </section>
    <section className="panel inbox-message" aria-label="协同工单详情">
      <div className="panel-heading"><h2>问题详情</h2>{active && <PageLink to={ticketPath(active.id)}>查看工单 →</PageLink>}</div>
      {active ? <QueryState query={detail}>{ticket => <>
        <div className="inbox-copy"><p>{ticket.content}</p><small>来源：{ticket.source} · <When value={ticket.createdAt} />{ticket.deadline && ` · 处理 DDL：${ticket.deadline}`}</small></div>
        <div className="issue-related">
          {active.student && <PageLink to={`/tickets?student=${active.student.id}#ticket-history`}>查看{active.student.name}的协同记录 →</PageLink>}
          {assigned && ticket.mentions.map(m => {
            const task = assigned.find(d => d.id === m.deliveryId);
            return <PageLink key={m.deliveryId} to={`/teaching/tasks/${m.deliveryId}`}>{task?.studentName} · {task?.content ?? '查看本人任务'}{task?.deadline && <small>交付 DDL：{task.deadline}</small>}</PageLink>;
          })}
        </div>
      </>}</QueryState> : <p className="biz-note">选择工单后，可在此查看问题内容。</p>}
    </section>
  </div>;
}

function AdvisorTickets({ initial }: { initial: string }) {
  const [chosen, choose] = useState(initial);
  const q = useRoster();
  return <QueryState query={q}>{roster => {
    const students = new Map<string, string>();
    const issues = new Map<string, Issue>();
    for (const p of roster.items) {
      if (!p.assignedToMe) continue;
      students.set(p.studentId, p.name);
      for (const t of p.tickets) issues.set(t.id, { ...t, student: { id: p.studentId, name: p.name } });
    }
    const id = chosen || students.keys().next().value;
    return <>
      <IssueList items={Array.from(issues.values())} />
      {!id ? <p className="biz-note">当前没有本人负责的学生。</p> : students.has(id) ?
        <StudentTickets key={id} student={{ id, name: students.get(id)! }} students={students} select={choose} />
        : <p role="alert">此学生不在本人名下，不能办理工单。<button type="button" className="text-action" onClick={() => choose('')}>返回名下学生</button></p>}
    </>;
  }}</QueryState>;
}

function TeacherTickets() {
  const q = useTeaching();
  return <QueryState query={q}>{v => <IssueList items={v.mentions} assigned={v.assigned} />}</QueryState>;
}

export function Tickets({ embedded = false }: { embedded?: boolean }) {
  const { session } = useWorkspace();
  const search = useLocation({ select: l => l.searchStr });
  const value = new URLSearchParams(search).get('student') ?? '';
  const initial = !embedded && new RegExp(`^${uuid}$`).test(value) ? value : '';
  return <section className="academic-page ticket-page">
    {embedded ? <div className="inbox-section"><h2>问题协同</h2><PageLink to="/tickets">{session.role === 'advisor' ? '发起问题与查看记录 →' : '查看待办工单 →'}</PageLink></div> :
      <PageTitle title="问题协同" eyebrow="协同工单">{session.role === 'teacher' ? '查看本人当前任务涉及的问题。' : `${session.role === 'advisor' ? '仅本人负责学生' : '仅本部门学生'} · 按关联交付通知老师 · 操作留痕`}</PageTitle>}
    {session.role === 'teacher' ? <TeacherTickets /> : session.role === 'advisor' ? <AdvisorTickets key={initial} initial={initial} /> :
      session.role === 'director' ? <DirectorTickets key={initial} initial={initial} /> : <AcademicTickets key={initial} initial={initial} />}
  </section>;
}

type Context = { close?: () => void; student?: Student; tasks?: Task[] };
function TicketView({ t, close, student, tasks }: { t: S['B2Ticket'] } & Context) {
  const { api, session } = useWorkspace();
  const save = useSave(async () => dataOrThrow(await api.POST('/tickets/{id}/close', { params: ids(t.id) })));
  const remind = useSave(async () => dataOrThrow(await api.POST('/tickets/{id}/reminders', {
    params: { path: { id: t.id }, header: { 'Idempotency-Key': crypto.randomUUID() } },
  })));
  const director = session.role === 'director';
  const pending = save.isPending || remind.isPending;
  const closed = t.closedAt ?? save.data?.closedAt;
  const name = t.studentName ?? student?.name;
  const active = t.mentions.some(m => m.active);
  const content = <div className="ticket-detail">
    <div className="panel-heading"><span className="badge" data-tone={closed ? 'green' : 'blue'}>{closed ? '已关闭' : '处理中'}</span><When value={t.createdAt} /></div>
    {closed && <div role="status"><Notice tone="success">问题已关闭，仅可查看历史记录。</Notice></div>}
    <Facts pairs={[[ '来源 / 学生', <>{t.source} · {session.role === 'academic' ? <StudentLink id={t.studentId}>{name ?? t.studentId}</StudentLink> : name ?? t.studentId}</>],
      ['处理 DDL', t.deadline ?? '未设'], ['工单编号', t.id], [t.actorName ? '发起人' : '发起人编号', t.actorName ?? t.actorId], ['可见范围', '仅内部协同，学生及家长不可见']]} />
    <h3>问题说明</h3><p className="academic-ticket-body">{t.content}</p>
    <h3>关联交付与老师</h3>
    {t.mentions.length ? <ul className="academic-log">{t.mentions.map(m => {
      const task = tasks?.find(d => d.id === m.deliveryId);
      return <li key={m.deliveryId}>
        {director ? <span>@{m.teacherName} · {m.content}{!m.active && '（关联已失效）'}</span> :
          session.role === 'academic' ? <DeliveryLink id={m.deliveryId}>{task?.content ?? '查看交付'}</DeliveryLink>
          : session.role === 'teacher' ? <PageLink to={`/teaching/tasks/${encodeURIComponent(m.deliveryId)}`}>查看本人任务</PageLink>
            : <PageLink to={`/advising/students/${encodeURIComponent(t.studentId)}/followups`}>{task?.content ?? '查看学生跟进'}</PageLink>}
        {task?.deadline && <small>交付 DDL：{task.deadline}</small>}
        <details><summary>查看关联编号</summary><small>交付 {m.deliveryId} · 教师绑定 {m.teacherBindingId}</small></details>
      </li>;
    })}</ul> : <p>没有可见提及项。</p>}
    <h3>协同记录</h3><ol className="academic-log">
      <li>{t.actorName} 发起问题 · <When value={t.createdAt} /></li>
      {t.reminders?.map(r => <li key={r.id}>{r.senderName} 催办了 {r.teacherNames.join('、')} · <When value={r.createdAt} /></li>)}
      {closed && <li>{t.closedByName} 关闭工单 · <When value={closed} /></li>}
    </ol>
    {director && !closed && <p className="biz-note">{active ? '仅催办仍负责原任务的老师，同一任课身份只收到一次。' : '原关联老师已失效，不能催办。'}</p>}
    {remind.isSuccess && !closed && <div role="status"><Notice tone="success">催办已送达关联老师的站内收件箱。</Notice></div>}
    {remind.notice}{save.notice}<div className="biz-actions">
      {close && <PageLink to={ticketPath(t.id)}>打开工单详情</PageLink>}
      {director && !closed && <button type="button" className="biz-primary" disabled={!active || save.blocked || remind.blocked} onClick={() => remind.submit()}>催办</button>}
      {session.role !== 'teacher' && !closed && <button className={director ? 'button outline' : 'biz-primary'} disabled={save.blocked || remind.blocked} onClick={() => save.submit()}>关闭工单</button>}
      {close && <button type="button" className="button outline" disabled={pending} onClick={close}>关闭</button>}
    </div>
  </div>;
  return close ? <AcademicDialog title={`${name ?? '工单'} · ${closed ? '已关闭问题' : '问题详情'}`} drawer={director || session.role === 'academic'} close={close} pending={pending}>{content}</AcademicDialog> : <section className="panel">{content}</section>;
}

export function Ticket({ id, close, student, tasks }: { id: string } & Context) {
  const { session } = useWorkspace();
  const q = useTicket(id);
  if (close) return q.isSuccess ? <TicketView t={q.data} close={close} student={student} tasks={tasks} /> :
    <AcademicDialog drawer={session.role === 'academic' || session.role === 'director'} title="工单详情" pending={false} close={close}>
      {q.isError ? <Failure error={q.error} retry={() => void q.refetch()} /> : <Loading />}
    </AcademicDialog>;
  return <div className="academic-sheet">
    <div className="page-heading"><PageTitle title="工单详情" eyebrow="问题协同" />
      <PageLink to={session.role !== 'teacher' && q.isSuccess ? `/tickets?student=${encodeURIComponent(q.data.studentId)}` : '/tickets'}>返回协同工单</PageLink>
    </div>
    <QueryState query={q}>{t => <TicketView t={t} />}</QueryState>
  </div>;
}
