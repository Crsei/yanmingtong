import { useState, type ReactNode } from 'react';
import { PageLink } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { When } from '../dossier/Records';
import { DeliveryLink, StudentLink, deliveryPath, kinds, studentPath, type S } from './shared';
import { DeliveryActionLink, DeliveryActions } from './DeliveryActions';

type Row = S['B2OverviewItem'];

function Deadline({ row }: { row: Row }) {
  const { alert, delivery } = row;
  return <>{delivery.deadline ? <When value={delivery.deadline} /> : '未设 DDL'}
    {alert && <small><span className="badge" data-tone={alert === 'near' ? 'amber' : 'red'}>{alert === 'near' ? '临近 DDL' : '逾期'}</span></small>}
  </>;
}

function grouped(rows: Row[], key: (row: Row) => string | undefined) {
  const groups = new Map<string, Row[]>();
  for (const row of rows) {
    const id = key(row);
    if (id === undefined) continue;
    const group = groups.get(id);
    if (group) group.push(row); else groups.set(id, [row]);
  }
  return groups;
}

export function DeliveryTable({ rows, detailed, ordered }: { rows: Row[]; detailed: boolean; ordered: boolean }) {
  const [selected, setSelected] = useState(new Set<string>());
  const [onlySelected, setOnlySelected] = useState(false);
  const [page, setPage] = useState(0);
  const columns = detailed ? ['学生 / 老师', '最近上课', '交付内容 / 目标', '学管回访', '交付状态', 'DDL / 风险', '操作']
    : ['学生', '交付内容', '目标', '进度', 'DDL', '状态', '备注', '老师 / 学管', '操作'];
  // Keep one student's work together unless an explicit DDL order takes priority.
  const groups = grouped(rows, ({delivery: d}) => detailed || ordered ? d.id : d.studentId);
  const visible = [...groups.values()].filter(group => !onlySelected || selected.has(group[0]!.delivery.studentId));
  const size = detailed ? 6 : 10;
  const pages = Math.ceil(visible.length / size);
  const current = Math.max(0, Math.min(page, pages - 1));
  return <>
    {!!selected.size && <div className="biz-actions academic-count">
      <strong>已选择 {selected.size} 位学生</strong>
      <button className="text-action" type="button" aria-pressed={onlySelected} onClick={() => { setOnlySelected(!onlySelected); setPage(0); }}>{onlySelected ? '查看全部' : '仅看已选'}</button>
      <button className="text-action" type="button" onClick={() => { setSelected(new Set()); setOnlySelected(false); setPage(0); }}>清空选择</button>
    </div>}
    <div className="table-scroll academic-table"><table className="academic-deliveries" data-detailed={detailed} aria-label={detailed ? '教学跟进明细' : '部门交付项目'}>
      <thead><tr>{columns.map(label => <th key={label} scope="col">{label}</th>)}</tr></thead>
      {visible.slice(current * size, (current + 1) * size).map(group => <tbody key={group[0]!.delivery.id} data-selected={selected.has(group[0]!.delivery.studentId)}>{group.map((row, i) => {
        const { delivery: d, studentName, advisorName, latestLesson, latestFollowUp, contactResult, feedback } = row;
        const teacher = row.teacherName || (d.teacherBindingId ? d.teacherBindingId.slice(0, 8) : '未有效指派');
        const status = <span className="badge" data-tone={d.completed ? 'green' : row.alert === 'overdue' ? 'red' : 'blue'}>{d.status || '未填状态'}</span>;
        return <tr key={d.id} data-alert={row.alert}>
          <td>{i === 0 ? <>
            {!detailed && <input type="checkbox" aria-label={`选择学生 ${studentName}`} checked={selected.has(d.studentId)} onChange={e => {
              const next = new Set(selected);
              if (e.target.checked) next.add(d.studentId); else next.delete(d.studentId);
              if (!next.size) setOnlySelected(false);
              setSelected(next);
            }} />}
            <strong><StudentLink id={d.studentId}>{studentName}</StudentLink></strong>
            {detailed && <small>{teacher} · {kinds[d.kind]}</small>}
          </> : <span className="academic-mobile">{studentName}</span>}</td>
          {detailed && <td data-label="最近上课">{latestLesson ? <When value={latestLesson} /> : '暂无上课记录'}</td>}
          <td data-label="交付内容"><DeliveryLink id={d.id}>{d.content}</DeliveryLink>
            <details><summary>{kinds[d.kind]} · 编号</summary><p>学生编号：{d.studentId}</p><p>交付编号：{d.id}</p>
              {d.teacherBindingId && <p>教师绑定：{d.teacherBindingId}</p>}{d.teacherId && <p>教师用户编号：{d.teacherId}</p>}
            </details>
            {detailed && <><small>目标：{d.target || '未填目标'}</small>{d.notes && <small>备注：{d.notes}</small>}</>}
          </td>
          {detailed ? <td data-label="学管回访">{latestFollowUp ? <When value={latestFollowUp} /> : '暂无回访记录'}
            {advisorName && <small>学管：{advisorName}</small>}{contactResult && <small>联系结果：{contactResult}</small>}{feedback && <small>反馈：{feedback}</small>}
          </td> : <td data-label="目标">{d.target || '未填目标'}</td>}
          <td data-label={detailed ? '交付状态' : '进度'}>{detailed && status}<span className="academic-progress" data-completed={d.completed}>{d.completed ? '已完成' : '未完成'}</span></td>
          <td data-label="DDL"><Deadline row={row} /></td>
          {!detailed && <><td data-label="状态">{status}</td><td data-label="备注">{d.notes || '—'}</td><td data-label="老师">{teacher}<small>学管：{advisorName || '—'}</small></td></>}
          <td><DeliveryActions id={d.id} advisor={d.studentId} report={detailed ? 'overview' : 'list'} /></td>
        </tr>;
      })}</tbody>)}
    </table></div>
    {pages > 1 && <nav className="pager" aria-label="交付分页">
      <button className="button outline" type="button" disabled={!current} onClick={() => setPage(current - 1)}>上一页</button>
      <span className="badge" data-tone="blue">{current + 1} / {pages}</span>
      <button className="button outline" type="button" disabled={current + 1 >= pages} onClick={() => setPage(current + 1)}>下一页</button>
    </nav>}
  </>;
}

export function Assignments({ rows, all, controls, filtered }: { rows: Row[]; all: Row[]; controls: ReactNode; filtered: boolean }) {
  const [staff, setStaff] = useState(false);
  const [role, setRole] = useState('advisor');
  const [selected, setSelected] = useState('');
  const [search, setSearch] = useState('');
  const advisor = role === 'advisor';
  const groups = staff ? grouped(all, ({delivery: d}) => advisor ? d.advisorId : d.kind === role ? d.teacherBindingId : undefined)
    : grouped(rows, row => row.delivery.studentId);
  const term = search.trim().toLowerCase();
  const name = (row: Row) => staff ? (advisor ? row.advisorName : row.teacherName) || '未登记姓名' : row.studentName;
  const options = [...groups].filter(([id, tasks]) => !term || id.includes(term) || name(tasks[0]!).toLowerCase().includes(term));
  const current = options.find(([id]) => id === selected) ?? options[0];
  const currentId = current?.[0];
  const tasks = current?.[1] ?? [];
  const students = staff ? grouped(tasks, row => row.delivery.studentId) : null;
  const plans = staff ? null : grouped(tasks, row => row.delivery.leadId);
  const overdue = tasks.filter(row => row.alert === 'overdue').length;
  return <div className="academic-assignment" data-staff={staff}>
    <section>
      <div className="biz-tabs">{['选择学生','查看服务人员'].map((label, i) => <button key={label} type="button" aria-pressed={staff === !!i} onClick={() => { setStaff(!!i); setSearch(''); setSelected(''); }}>{label}</button>)}</div>
      <div className="biz-toolbar academic-filters"><label className="biz-field">
        <input type="search" aria-label={staff ? '查找服务人员' : '查找待分配学生'} value={search} placeholder={staff ? '搜索姓名 / 编号' : '搜索学生 / 编号'} onChange={e => setSearch(e.target.value)} />
      </label></div>
      {staff && <div className="academic-roles">{Object.entries({advisor: '专业学管', ...kinds}).map(([k, label]) => <button type="button" key={k} aria-pressed={role === k} onClick={() => { setRole(k); setSearch(''); setSelected(''); }}>{label}</button>)}</div>}
      <div className="academic-choices">{options.map(([id, items]) => <button type="button" key={id} aria-pressed={currentId === id} onClick={() => setSelected(id)}>
        <span className="academic-tick" aria-hidden="true">{currentId === id && '✓'}</span>
        <span><strong>{name(items[0]!)}</strong><small>编号 {id.slice(0, 8)} · {items.length} 项交付</small></span>
        <span className="badge">{currentId === id ? '已选' : staff ? '已分配' : '待指派'}</span>
      </button>)}</div>
    </section>
    <section>
      <div className="page-heading">
        <div><h3>{staff ? '负责学生与交付' : '分配服务人员'}</h3>
          <small role="status">{tasks[0] && `${name(tasks[0])} · `}{students ? `${students.size} 名学生 · ${tasks.length} 项交付` : `${tasks.length} 项待指派 · ${options.length} 名学生匹配`}</small>
        </div>
        {!staff && <details className="academic-assignment-filters" open={filtered}>
          <summary>{filtered ? '已筛选交付' : '筛选交付'}</summary>{controls}
        </details>}
        {staff && <small>按当前指派汇总，非完整人员名单</small>}
      </div>
      {!tasks.length && <Empty title={staff ? '没有匹配的服务人员' : '没有匹配的交付'}>{search || filtered ? '请调整搜索条件或类别。' : staff ? '本部门尚无此类别的有效指派。' : '暂无待分配交付，可切换至查看服务人员。'}</Empty>}
      <div className="academic-cards">
        {plans && [...plans].map(([lead, items]) => {
          const { delivery: d, advisorName } = items[0]!;
          return <article className="biz-card" key={lead}>
            <div className="page-heading"><strong>专业学管</strong><span className="badge" data-tone={d.advisorId ? 'green' : undefined}>{d.advisorId ? '已分配' : '待分配'}</span></div>
            <div className="academic-card-person"><span className="academic-avatar" aria-hidden="true">{advisorName?.slice(-2) || '学管'}</span>
              <div>{advisorName || d.advisorId || '未指派学管'}<small>计划 {lead.slice(0,8)} · {items.length} 项待指派交付</small></div>
            </div>
            <div className="biz-actions"><PageLink to={`${studentPath(d.studentId)}#advisor`}>更换学管</PageLink><StudentLink id={d.studentId}>学生履约计划</StudentLink></div>
          </article>;
        })}
        {students ? [...students].map(([id, work]) => {
          const first = work[0]!;
          const late = work.some(row => row.alert === 'overdue');
          return <article className="biz-card" key={id} data-alert={late ? 'overdue' : undefined}>
            <div className="academic-card-person"><span className="academic-avatar" aria-hidden="true">{first.studentName.slice(-2)}</span>
              <div><StudentLink id={id}>{first.studentName}</StudentLink><small>{work.length} 项交付</small></div>
              <span className="badge" data-tone={late ? 'red' : 'green'}>{late ? '已逾期' : '已分配'}</span>
            </div>
            {work.map(({ delivery: d }) => <div key={d.id} className="academic-card-task">
              <DeliveryLink id={d.id}>{d.content}</DeliveryLink>
              <small>{kinds[d.kind]} · {d.deadline || '未设 DDL'} · {d.status || '未填状态'}</small>
              <div className="biz-actions"><DeliveryActionLink id={d.id} action="assign">教师分配</DeliveryActionLink><DeliveryActionLink id={d.id} action="adjust">调整 DDL</DeliveryActionLink></div>
            </div>)}
            <PageLink to={`${studentPath(id)}#advisor`}>更换学管</PageLink>
          </article>;
        }) : tasks.map(({ delivery: d, alert }) => <article className="biz-card" key={d.id} data-alert={alert}>
          <div className="page-heading"><strong>{kinds[d.kind]}</strong>
            <span className="badge" data-tone={alert === 'overdue' ? 'red' : undefined}>{alert === 'overdue' ? '已逾期 · ' : ''}待指派</span></div>
          <div><DeliveryLink id={d.id}>{d.content}</DeliveryLink><small>{d.target || '未填目标'} · {d.deadline || '未设 DDL'}</small></div>
          <div className="biz-actions">
            {d.kind === 'other' ? <DeliveryActionLink id={d.id} action="deadline">修改服务类别</DeliveryActionLink> : <DeliveryActionLink id={d.id} action="assign">教师分配</DeliveryActionLink>}
            <DeliveryActionLink id={d.id} action="adjust">调整 DDL</DeliveryActionLink>
          </div>
        </article>)}
      </div>
      {!!tasks.length && <footer className="academic-assignment-footer">
        {!!overdue && <p>当前有 {overdue} 项交付已逾期，请核对负责人和截止日期。</p>}
        {staff ? '选择交付可核对具体目标和人员。' : '教师按交付逐项确认，学管按服务计划调整。'}
      </footer>}
    </section>
  </div>;
}

export function DeliveryBoard({ rows }: { rows: Row[] }) {
  const columns = grouped(rows, row => row.alert === 'overdue' ? 'overdue' : `status:${row.delivery.status}`);
  return <div className="academic-board">{[...columns].map(([key, items]) => <section key={key} data-overdue={key === 'overdue'}>
    <h3>{key === 'overdue' ? '已逾期' : items[0]!.delivery.status || '未填状态'} <span className="badge">{items.length}</span></h3>
    {items.map(({ delivery: d, studentName, teacherName, alert }) => <article className="biz-card" key={d.id} data-alert={alert}>
      <div className="page-heading"><span className="badge" data-tone="blue">{kinds[d.kind]}</span>
        <span className="badge" data-tone={alert === 'overdue' ? 'red' : alert === 'near' ? 'amber' : d.completed ? 'green' : 'blue'}>{alert === 'near' ? '临近 DDL' : d.status || '未填状态'}</span></div>
      <strong><DeliveryLink id={d.id}>{d.content}</DeliveryLink></strong><StudentLink id={d.studentId}>{studentName}</StudentLink>
      <p>{d.target || '未填目标'}</p><small>{d.completed ? '已完成' : '未完成'} · {teacherName || '未登记教师姓名'}</small>
      <span>DDL {d.deadline || '未设置'}</span><DeliveryActions id={d.id} report="list" />
    </article>)}
  </section>)}</div>;
}

// Only DDL is known. Plot civil-date milestones, not inferred task durations or percentages.
export function DeliveryTimeline({ rows, today }: { rows: Row[]; today: string }) {
  const [start, setStart] = useState(today);
  const firstDay = Date.parse(start);
  const days = Array.from({ length: 7 }, (_, i) => new Date(firstDay + i * 86400000).toISOString().slice(0, 10));
  const visible = rows.filter(row => row.delivery.deadline && days.includes(row.delivery.deadline));
  return <>
    <div className="biz-actions">
      <button type="button" className="button outline" disabled={start < '0001-01-08'} onClick={() => setStart(new Date(firstDay - 7 * 86400000).toISOString().slice(0, 10))}>前 7 天</button>
      <input type="date" aria-label="时间轴起始日期" min="0001-01-01" max="9999-12-25" value={start} onChange={e => { if (e.target.value && e.target.validity.valid) setStart(e.target.value); }} />
      <button type="button" className="button outline" onClick={() => setStart(today)}>今天</button>
      <button type="button" className="button outline" disabled={start > '9999-12-18'} onClick={() => setStart(new Date(firstDay + 7 * 86400000).toISOString().slice(0, 10))}>后 7 天</button>
      <span className="biz-note">本时段 {visible.length} 项到期 · 仅展示 DDL，不代表服务周期</span>
    </div>
    <div className="table-scroll academic-timeline"><table>
      <colgroup><col /><col />{days.map(day => <col key={day} data-today={day === today} data-weekend={[0,6].includes(new Date(day).getUTCDay())} />)}</colgroup>
      <thead><tr><th>学生 / 交付</th><th>交付老师</th>{days.map(day => <th key={day} aria-current={day === today ? 'date' : undefined}>{day.slice(5)}<small>{'日一二三四五六'[new Date(day).getUTCDay()]}</small></th>)}</tr></thead>
      <tbody>{visible.map(({ studentName, delivery: d, teacherName, alert }) => <tr key={d.id}>
        <td data-alert={alert}>{studentName} · <DeliveryLink id={d.id}>{d.content}</DeliveryLink><small>{kinds[d.kind]} · {d.deadline}</small></td>
        <td>{teacherName || '—'}</td>
        {days.map(day => <td key={day}>{day === d.deadline && <PageLink to={`${deliveryPath(d.id)}#deadline`}><span className="badge" data-tone={alert === 'overdue' ? 'red' : d.completed ? 'green' : alert === 'near' ? 'amber' : 'blue'}>{d.status || '调整 DDL'}</span></PageLink>}</td>)}
      </tr>)}</tbody>
    </table></div>
  </>;
}
