import { useState } from 'react';
import { useLocation } from '@tanstack/react-router';
import { HomePublications, LectureCards } from './Catalogue';
import { PageRows, TeachingDialog, libraryKinds, useLibrary } from '../teaching/common';
import { MaterialIcon, Preview } from '../teaching/Library';
import '../teaching/teaching.css';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { DownloadFile, PageLink, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { categories, FrozenNotice, label, Stamp, taskKind, useLearnerWrite, useResults, type StudentSchema } from './shared';

type Dashboard = StudentSchema['B5PDashboard'];
const statusName = (task: Dashboard['tasks'][number]) => task.completed ? '已完成' : task.status === 'open' ? '进行中' : task.status;
function latestProgress(data: Dashboard) {
  const latest = new Map<string, StudentSchema['B5PProgress']>();
  for (const progress of data.progress) {
    const previous = latest.get(progress.deliveryId);
    if (!previous || Date.parse(previous.createdAt) <= Date.parse(progress.createdAt)) latest.set(progress.deliveryId, progress);
  }
  return latest;
}

// The durable inbox keeps a row per attachment. Only collapse rows sharing a
// server-issued dispatch ID; equal bodies or timestamps need not be one send.
function messageThreads(messages: Dashboard['messages']) {
  const seen = new Set<string>();
  return messages.filter(({ dispatchId }) => {
    if (!dispatchId) return true;
    if (seen.has(dispatchId)) return false;
    seen.add(dispatchId);
    return true;
  });
}

export function Home({ data }: { data: Dashboard }) {
  const { profile, tasks } = data;
  const messages = messageThreads(data.messages);
  const program = profile.programs[0];
  const pending = tasks.filter(task => !task.completed);
  const progress = latestProgress(data);
  return <div className="student-dashboard">
    <section className="student-welcome">
      <div>
        <h2>每一步努力，都更接近理想院校。</h2>
        <p>你好，{profile.name}。{pending.length ? `今天还有 ${pending.length} 项待办，记得查看老师的最新反馈。` : '目前没有待办任务。'}</p>
        <small>{[program?.classType, program?.cohort, profile.school, profile.major].filter(Boolean).join(' · ')}</small>
      </div>
    </section>
    <Panel title="我的任务" actions={<PageLink to="/student/tasks"><span className="sr-only">我的交付任务 · </span>全部任务 →</PageLink>}>
      {pending.length ? <ul className="student-next">{pending.slice(0, 3).map(task => {
        const current = progress.get(task.id);
        return <li key={task.id}>
          <span className="badge" data-tone="blue">{taskKind(task.kind)}</span>
          <span>{task.content}</span><small>{task.deadline ? `${task.deadline.slice(5)} 前` : '未设截止'}</small>
          <span>{current ? `${current.percent}%` : '暂无进度'}</span>
          <PageLink to={`/student/tasks#task-${task.id}`}>查看 →</PageLink>
        </li>;
      })}</ul> : <Empty title="暂无待办">接到新任务后，可在这里查看进度和截止时间。</Empty>}
    </Panel>
    <Panel title="信息通知" actions={<PageLink className="badge" to="/student/feed">{messages.length ? `${messages.length} 条消息` : '全部消息 →'}</PageLink>}>
      {messages.length ? <ul className="student-recent">{messages.slice(-3).reverse().map(m => <li key={m.id}>
        <PageLink to={`/student/feed#${m.id}`}>{label(m.senderRole)}消息 · {m.body}</PageLink><Stamp value={m.createdAt} />
      </li>)}</ul> : <Empty title="暂无消息">有新反馈时会显示在这里。</Empty>}
    </Panel>
    <HomePublications />
  </div>;
}

function Education({ profile }: { profile: Dashboard['profile'] }) {
  const { api } = useWorkspace();
  const change = useLearnerWrite(async (body: StudentSchema['B5PEducationInput']) => {
    const updated = dataOrThrow(await api.PUT('/student/me/education', { body }));
    return `已保存：${updated.school} · ${updated.grade} · ${updated.major}`;
  });
  return <form className="biz-fields" onSubmit={e => { e.preventDefault(); const f = new FormData(e.currentTarget); change.submit({ school: String(f.get('school')).trim(), grade: String(f.get('grade')).trim(), major: String(f.get('major')).trim() }); }}>
    <label className="biz-field">院校<input required name="school" defaultValue={profile.school ?? ''} maxLength={1024} /></label>
    <label className="biz-field">年级<input required name="grade" defaultValue={profile.grade ?? ''} maxLength={1024} /></label>
    <label className="biz-field">专业<input required name="major" defaultValue={profile.major ?? ''} maxLength={1024} /></label>
    <div className="biz-actions"><button className="biz-primary" disabled={change.locked}>保存学籍信息</button></div>{change.feedback}</form>;
}
export function Profile({ profile }: { profile: Dashboard['profile'] }) {
  const results = useResults();
  return <><Panel title={profile.name}><p>{profile.school || '院校未填写'} · {profile.grade || '年级未填写'} · {profile.major || '专业未填写'}</p><QueryState query={results}>{r => r.admission?.frozen ? <FrozenNotice /> : <Education profile={profile} />}</QueryState></Panel>
    <Panel title="我的服务项目">{profile.programs.length ? <div className="biz-cards">{profile.programs.map(p => <article key={p.leadId} className="biz-card"><h3>{p.classType || '服务项目'}</h3><dl className="biz-facts"><div><dt>届别</dt><dd>{p.cohort || '未填写'}</dd></div><div><dt>签约院校专业</dt><dd>{p.schoolMajor || '未填写'}</dd></div><div><dt>来源</dt><dd>{p.source || '未填写'}</dd></div></dl></article>)}</div> : <Empty title="暂无服务项目">这里展示已关联本人的服务项目信息。</Empty>}</Panel></>;
}

function OutcomeLink({ url }: { url: string }) {
  let parsed: URL;
  try { parsed = new URL(url); } catch { return <span>成果链接不可用</span>; }
  return ['http:', 'https:'].includes(parsed.protocol) && !parsed.username && !parsed.password ? <a href={parsed.href} target="_blank" rel="noopener noreferrer" referrerPolicy="no-referrer">查看成果链接</a> : <span>成果链接不可用</span>;
}
function ProgressTable({ rows, titles }: { rows: Dashboard['progress']; titles: Map<string, string> }) {
  return <div className="table-scroll"><table>
    <thead><tr><th>记录时间</th><th>任务</th><th>老师反馈</th><th>完成进度</th></tr></thead>
    <tbody>{rows.map(p => <tr key={p.id}>
      <td><Stamp value={p.createdAt} /></td><td>{titles.get(p.deliveryId)}</td><td>{p.description || '未填写'}</td><td>{p.percent}%</td>
    </tr>)}</tbody>
  </table></div>;
}
export function Tasks({ data }: { data: Dashboard }) {
  const [kind, setKind] = useState('');
  const [history, setHistory] = useState(false);
  const available = new Set<string>(categories);
  const outcomes = new Map(data.outcomes.map(o => [o.deliveryId, o]));
  for (const t of data.tasks) available.add(t.kind);
  const tasks = kind ? data.tasks.filter(t => t.kind === kind) : data.tasks;
  const titles = new Map(tasks.map(t => [t.id, t.content]));
  const progress = data.progress.filter(p => titles.has(p.deliveryId)).reverse();
  const latest = latestProgress(data);
  const { profile } = data;
  const pending = data.tasks.filter(t => !t.completed);
  const due = pending.find(t => t.deadline);
  return <div className="student-record">
    <section className="panel student-basics">
      <div className="panel-heading">
        <h2>{profile.name}</h2>
        <span className="badge" data-tone="green">{pending.length ? '服务进行中' : `交付任务 ${data.tasks.length} 项`}</span>
        <small>学生 ID：{profile.id}</small>
        <PageLink to="/student/me">维护学籍 →</PageLink>
      </div>
      <dl className="biz-facts">
        <div><dt>学校</dt><dd>{profile.school || '未填写'}</dd></div>
        <div><dt>年级 / 专业</dt><dd>{[profile.grade, profile.major].filter(Boolean).join(' / ') || '未填写'}</dd></div>
        <div><dt>班型 / 届别</dt><dd>{profile.programs.map(p => [p.classType, p.cohort].filter(Boolean).join(' / ')).filter(Boolean).join('、') || '未填写'}</dd></div>
        <div><dt>学生来源</dt><dd>{profile.programs.map(p => p.source).filter(Boolean).join('、') || '未填写'}</dd></div>
        <div><dt>签约院校 / 专业</dt><dd>{profile.programs.map(p => p.schoolMajor).filter(Boolean).join('、') || '未填写'}</dd></div>
        <div><dt>最终录取</dt><dd><PageLink to="/student/applications">查看投递与去向</PageLink></dd></div>
      </dl>
    </section>
    <Panel title="学习服务过程" actions={<a href="#student-deliveries">查看全部记录 →</a>}>
      {data.tasks.length ? <ul className="learning-status">{data.tasks.map(task => {
        const current = latest.get(task.id);
        return <li key={task.id}>
          <span>{taskKind(task.kind)}</span>
          <a href={`#task-${task.id}`} onClick={() => setKind('')}>{task.content}</a>
          <span>{statusName(task)}</span>
          {current ? <span><progress value={current.percent} max="100" aria-label={`${task.content}进度`} /> {current.percent}%</span> : <small>暂未登记</small>}
        </li>;
      })}</ul> : <p className="biz-note">暂无学习任务。</p>}
      <div className="student-process-links"><PageLink to="/student/materials">上传个人材料</PageLink><PageLink to="/student/feed">查看学习消息</PageLink><PageLink to="/student/resources">教学资料</PageLink></div>
    </Panel>
    <Panel title="合同与服务" actions={<PageLink className="badge" to="/student/materials">管理任务关联材料</PageLink>}>
      {profile.programs.length ? profile.programs.map(p => <div className="student-program" key={p.leadId}>
        <h3>{p.classType || '服务项目'}</h3><p>{[p.cohort, p.schoolMajor].filter(Boolean).join(' · ') || '未填写院校专业'}</p>
      </div>) : <p className="biz-note">暂无关联服务项目。</p>}
      <h3>服务进度摘要</h3>
      <dl className="student-service-summary">
        <div><dt>交付任务</dt><dd>已完成 {data.tasks.length - pending.length} 项 · 待完成 {pending.length} 项</dd></div>
        {due && <div><dt>最近截止</dt><dd>{due.deadline} · {due.content}</dd></div>}
        <div><dt>个人材料</dt><dd>已保存 {data.materials.length} 份 · 已关联 {data.materials.filter(m => m.deliveryId).length} 份</dd></div>
      </dl>
      <p className="biz-note">只有主动关联到任务的个人材料才会共享给相应老师。</p>
    </Panel>
    <section className="panel" id="student-deliveries">
      <div className="panel-heading"><h2>交付任务 × {tasks.length}</h2>
        {progress.length > 0 && <button className="text-action" onClick={() => setHistory(true)}>查看历史进度 →</button>}
      </div>
      <label className="biz-field student-task-filter">任务类别<select value={kind} onChange={e => setKind(e.target.value)}><option value="">全部任务</option>{[...available].map(k => <option key={k} value={k}>{taskKind(k)}</option>)}</select></label>
      {tasks.length ? tasks.map(t => {
        const outcome = outcomes.get(t.id);
        return <article className="delivery-record" key={t.id} id={`task-${t.id}`}>
          <div className="delivery-stage">
            <span className="badge" data-tone="green">{taskKind(t.kind)}</span>
            <span>当前阶段：{statusName(t)}</span>
            {latest.has(t.id) && <span className="badge" data-tone="blue">完成度：{latest.get(t.id)?.percent}%</span>}
          </div>
          <h3>{t.content}</h3>
          <p>交付要求：{t.target || '未填写'} · 截止：{t.deadline || '未设定'}</p>
          {outcome && <div><h4>{taskKind(outcome.kind)}成果</h4>{outcome.detail.status && <p>状态：{label(outcome.detail.status)}</p>}{outcome.detail.percent != null && <p>进度：{outcome.detail.percent}%</p>}{outcome.detail.attribution && <p>署名：{outcome.detail.attribution}</p>}{outcome.detail.resultUrl && <OutcomeLink url={outcome.detail.resultUrl} />}</div>}
        </article>;
      }) : <Empty title="暂无此类任务">已分配给本人的服务任务会显示在这里。</Empty>}
    </section>
    <Panel title="进度记录与完成进度" actions={data.progress.length > 0 && <button className="text-action" onClick={() => { setKind(''); setHistory(true); }}>全部记录 →</button>}>
      {progress.length ? <ProgressTable rows={progress.slice(0, 4)} titles={titles} /> : <p className="biz-note">暂无进度记录。</p>}
    </Panel>
    {history && <TeachingDialog title="历史进度" drawer onDismiss={() => setHistory(false)}>
      <p className="biz-note">{kind ? taskKind(kind) : '全部任务'} · 按记录时间从新到旧排列</p>
      <PageRows items={progress} size={10} unit="条进度">{rows => <ProgressTable rows={rows} titles={titles} />}</PageRows>
    </TeachingDialog>}
  </div>;
}

function DispatchAttachments({ messages, dispatchId }: { messages: Dashboard['messages']; dispatchId: string }) {
  const library = useLibrary();
  const [preview, setPreview] = useState('');
  const rows = messages.filter(m => m.dispatchId === dispatchId);
  return <div className="student-attachment">
    <strong>随附资料 · {rows.length} 份</strong>
    <QueryState query={library}>{({ items }) => {
      const files = rows.flatMap(m => {
        const item = m.fileId && items.find(f => f.fileId === m.fileId);
        return item ? [item] : [];
      });
      const opened = files.find(f => f.fileId === preview);
      return <>
        {files.map(f => <div className="biz-actions" key={f.fileId}>
          <span>{f.title}</span>
          <button type="button" className="text-action" onClick={() => setPreview(f.fileId)} aria-label={`预览 ${f.title}`}>预览</button>
          <DownloadFile id={f.fileId}>下载消息附件</DownloadFile>
        </div>)}
        {rows.length > files.length && <p className="biz-note">{rows.length - files.length} 份资料已不再开放。</p>}
        {opened && <Preview item={opened} onDismiss={() => setPreview('')} />}
      </>;
    }}</QueryState>
  </div>;
}

export function Feed({ messages }: { messages: Dashboard['messages'] }) {
  const hash = useLocation({ select: state => state.hash });
  const [selected, setSelected] = useState('');
  const [role, setRole] = useState('');
  const visible = messageThreads(role ? messages.filter(m => m.senderRole === role) : messages);
  const target = messages.find(m => m.id === (selected || hash));
  const active = visible.find(m => m === target || (target?.dispatchId && m.dispatchId === target.dispatchId)) ?? visible.at(-1);
  return <>
    <div className="student-mail">
      <section className="panel">
        <div className="mail-tabs" role="group" aria-label="按发件身份筛选">
          {['', 'academic', 'advisor', 'teacher'].map(r => <button key={r} type="button" aria-pressed={role === r} onClick={() => setRole(r)}>{r ? label(r) : '全部'}消息</button>)}
        </div>
        {visible.length ? <ul>{visible.slice().reverse().map(m => <li key={m.id}>
          <button type="button" aria-pressed={active?.id === m.id} onClick={() => setSelected(m.id)}>
            <span className="portal-avatar">{label(m.senderRole).slice(0,2)}</span>
            <strong>{label(m.senderRole)}消息</strong><Stamp value={m.createdAt} />
            <span>{m.body.slice(0, 28)}{m.body.length > 28 ? '…' : ''}</span>
          </button>
        </li>)}</ul> : <Empty title="暂无学习消息">收到该类消息后会在这里展示。</Empty>}
      </section>
      <Panel title="消息详情" actions={<PageLink to="/inbox">系统通知与订阅提醒</PageLink>}>
        {active ? <article>
          <header><strong>{label(active.senderRole)}消息</strong> · <Stamp value={active.createdAt} /></header>
          <p>{active.body}</p>
          {active.dispatchId ? <DispatchAttachments key={active.dispatchId} messages={messages} dispatchId={active.dispatchId} /> :
          active.fileId && <div className="student-attachment"><strong>附加文件</strong>
            <DownloadFile key={active.fileId} id={active.fileId}>下载消息附件</DownloadFile>
          </div>}
        </article> : <p className="biz-note">暂无可查看的消息。</p>}
      </Panel>
    </div>
    <LectureCards />
  </>;
}
export function TeachingResources() {
  const hash = useLocation({ select: state => state.hash });
  const [kind, setKind] = useState(Object.hasOwn(libraryKinds, hash) ? hash : '');
  const [search, setSearch] = useState('');
  const [preview, setPreview] = useState('');
  const library = useLibrary();
  return <div className="student-library">
    <div className="page-heading">
      <div className="mail-tabs" role="group" aria-label="资料类别">
        {['', ...Object.keys(libraryKinds)].map(k => <button key={k} type="button" aria-pressed={kind === k} onClick={() => setKind(k)}>{k ? label(k) : '全部资料'}</button>)}
      </div>
      <input type="search" aria-label="搜索资料标题" placeholder="搜索资料标题" value={search} onChange={e => setSearch(e.target.value)} />
    </div>
    <QueryState query={library}>{list => {
      const term = search.trim().toLowerCase();
      const items = list.items.filter(m => (!kind || m.category === kind) && m.title.toLowerCase().includes(term));
      const selected = items.find(m => m.id === preview);
      return items.length ? <>
        <PageRows items={items} size={6} unit="份资料" key={`${kind}:${term}`}>{page =>
          <div className="student-file-grid">{page.map(m => <article className="panel" key={m.id}>
            <button className="student-cover" aria-label={`预览 ${m.title}`} onClick={() => setPreview(m.id)}>
              <span className="teach-document" data-kind={m.category}><MaterialIcon category={m.category} /></span>
            </button>
            <div className="student-file-meta"><h2>{m.title}</h2><span className="badge" data-tone="blue">{label(m.category)}</span><small>版本 {m.version}</small></div>
            <div className="student-file-actions"><DownloadFile id={m.fileId}>下载教学资料</DownloadFile>
              <button className="button outline" onClick={() => setPreview(m.id)}>查看</button></div>
          </article>)}</div>}
        </PageRows>
        {selected && <Preview key={selected.fileId} item={selected} onDismiss={() => setPreview('')} />}
      </> : <Empty title="暂无符合条件的已开放资料">资料库仅显示当前授权范围。</Empty>;
    }}</QueryState>
    <p className="biz-note">资料仅供本人学习使用，请勿转发。<PageLink to="/student/admissions">查看公开讲座与资讯 →</PageLink></p>
  </div>;
}
