import { lazy, Suspense, useState } from 'react';
import { Link } from '@tanstack/react-router';
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { PageLink, QueryState } from '../../ui/Business';
import { workspaceAvailable } from '../portal/availability';
import type { Role } from '../portal/catalog';

const noticeFilters = ['全部通知', '未读', '已读'] as const;
const Collaborations = lazy(() => import('../academic/Tickets').then(({ Tickets }) => ({ default: Tickets })));
const Announcements = lazy(() => import('./Announcements'));
const ReceivedAnnouncement = lazy(() => import('./Announcements').then(m => ({ default: m.ReceivedAnnouncement })));
const calendarDay = new Intl.DateTimeFormat('sv-SE', { year: 'numeric', month: '2-digit', day: '2-digit' });

type Notice = components['schemas']['Notification'];
const label: Readonly<Record<string, string>> = {
  'file.ready': '文件已就绪', 'academic.intake': '新生教务交接', 'finance.intake': '合同收款交接',
  'edu.advisor.assigned': '新的学管分配', 'edu.teacher.assigned': '新的授课任务', 'edu.ticket.mention': '工单中提到了你',
  'edu.ddl.near': '交付即将到期', 'edu.ddl.overdue': '交付已逾期', 'opportunity.reminder': '报名截止提醒',
  'edu.delivery.reminder': '交付催办', 'edu.ticket.reminder': '问题催办', 'department.announcement': '部门公告',
  'lecture.reminder': '讲座提醒', 'advising.message': '学管消息', 'material.released': '新资料已开放',
};
const explanation: Readonly<Record<string, string>> = {
  'academic.intake': '新生已完成签约，请核对服务计划并安排交付。',
  'finance.intake': '收到新合同，请核对收款计划与应收余额。',
  'edu.advisor.assigned': '有学生分配到你名下，可在专业学生列表查看跟进进度。',
  'edu.teacher.assigned': '你收到一项新的授课任务，请查看交付要求与截止时间。',
  'edu.ticket.mention': '有协同问题关联到你的授课任务，请打开工单查看问题说明。',
  'edu.ticket.reminder': '负责人催办了你当前任务关联的问题，请查看工单和处理期限。',
  'edu.ddl.near': '交付即将到期，请核对任务进度和截止时间。',
  'edu.ddl.overdue': '交付已超过计划截止时间，请查看任务的最新状态。',
  'opportunity.reminder': '关注的报名即将截止，请及时核对招生通知。',
  'lecture.reminder': '你订阅的讲座即将开始，请核对讲座安排。',
  'advising.message': '收到学管发送的学习消息，可在消息通知中查看正文。',
  'material.released': '有新的教学资料向你开放，请前往消息通知查收。',
};
const clock = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' });
function useNotices(cursor?: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['inbox', cursor ?? 'latest'], refetchInterval: 60_000,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/me/notifications', {
      params: { query: { limit: 20, cursor } }, signal,
    })),
  });
}
function destination(item: Notice, role: Role) {
  const id = encodeURIComponent(item.resourceId);
  switch (item.kind) {
    case 'academic.intake': return role === 'academic' && `/academic/intakes/${id}`;
    case 'finance.intake': return role === 'finance' && `/finance/contract-intakes/${id}`;
    case 'edu.ticket.mention': case 'edu.ticket.reminder': return role === 'teacher' && `/tickets/${id}`;
    case 'edu.teacher.assigned': return role === 'teacher' && `/teaching/tasks/${id}`;
    case 'edu.advisor.assigned': return role === 'advisor' && '/advising/students';
    case 'edu.ddl.near': case 'edu.ddl.overdue':
      return role === 'academic' ? `/academic/deliveries/${id}` : role === 'teacher' ? `/teaching/tasks/${id}` : role === 'advisor' && '/advising/students';
    case 'opportunity.reminder': case 'lecture.reminder': return role === 'student' && '/student/admissions';
    case 'advising.message': case 'material.released': return role === 'student' && '/student/feed';
  }
}
function ReminderBody({ id }: { id: string }) {
  const {api} = useWorkspace();
  const query = useQuery({ queryKey: ['portal', 'delivery-reminder', id],
    queryFn: async ({signal}) => dataOrThrow(await api.GET('/academic/delivery-reminders/{id}', {params: {path: {id}}, signal})),
  });
  return <QueryState query={query}>{message => <div className="reminder-body">
    <p>{message.body}</p>
    <PageLink to={`/teaching/tasks/${encodeURIComponent(message.deliveryId)}`}>打开授课任务</PageLink>
  </div>}</QueryState>;
}
function Reminder({ id, read }: { id: string; read: boolean }) {
  const [open, setOpen] = useState(false);
  return <div>
    <button className="text-action notice-title" type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
      <span className={read ? 'notice-dot read' : 'notice-dot'} aria-hidden="true" />{open ? '收起交付催办' : '查看交付催办'}
    </button>
    {open && <ReminderBody id={id} />}
  </div>;
}
function NoticeTitle({ item, onSelect }: { item: Notice; onSelect?: () => void }) {
  const {session} = useWorkspace();
  const available = workspaceAvailable(session);
  if (available && session.role === 'teacher' && item.kind === 'edu.delivery.reminder') {
    return <Reminder id={item.resourceId} read={!!item.readAt} />;
  }
  if (available && item.kind === 'department.announcement') {
    const name = <><span className={item.readAt ? 'notice-dot read' : 'notice-dot'} aria-hidden="true" />{item.title ?? '部门公告'}</>;
    return onSelect ? <button type="button" className="text-action notice-title" onClick={onSelect}>{name}</button>
      : <PageLink className="notice-title" to={`/inbox?notice=${item.id}`}>{name}</PageLink>;
  }
  const to = available && destination(item, session.role);
  const title = label[item.kind] ?? '业务通知';
  return <span className="notice-title"><span className={item.readAt ? 'notice-dot read' : 'notice-dot'} aria-hidden="true" />{to ? <PageLink to={to}>{title}</PageLink> : title}</span>;
}
function NoticeTime({ at }: { at: string }) { return <time dateTime={at}>{clock.format(new Date(at))}</time>; }

export function RecentNotices() {
  const query = useNotices();
  if (query.isPending) return <Loading>正在读取通知…</Loading>;
  if (query.isError) return <Failure error={query.error} retry={() => void query.refetch()} />;
  if (!query.data.items.length) return <Empty title="暂无消息">有新的业务进展时，通知会出现在这里。</Empty>;
  return <ul className="recent-list">{query.data.items.slice(0, 4).map(item => <li key={item.id}>
    <div><NoticeTitle item={item} /><span className="sr-only">{item.readAt ? '已读' : '未读'}</span></div><NoticeTime at={item.createdAt} />
  </li>)}</ul>;
}

function NotificationDesk({ query, cursor, mark, saving, error, notice }: {
  query: UseQueryResult<components['schemas']['NotificationPage']>;
  cursor?: string;
  notice?: string;
  mark: (id: string) => void;
  saving: boolean;
  error: unknown;
}) {
  const { session } = useWorkspace();
  const [selectedId, select] = useState(notice ?? '');
  const canPublish = session.role === 'director' || session.role === 'academic' || session.role === 'finance';
  const [publishing, setPublishing] = useState(false);
  const [openedReminder, open] = useState('');
  const [filter, setFilter] = useState<typeof noticeFilters[number]>('全部通知');
  const [search, setSearch] = useState('');
  const [day, setDay] = useState('');
  const term = search.trim();
  const visible = query.data?.items.filter(item =>
    (filter === '全部通知' || (filter === '已读') === !!item.readAt) &&
    (!day || calendarDay.format(new Date(item.createdAt)) === day) &&
    ((label[item.kind] ?? '业务通知').includes(term) || item.title?.includes(term)));
  const current = visible?.find(n => n.id === selectedId) ?? visible?.[0];
  const to = current && destination(current, session.role);
  const isReminder = (item: Notice) => session.role === 'teacher' && item.kind === 'edu.delivery.reminder';
  const selectMessage = (item: Notice) => {
    select(item.id);
    open(isReminder(item) ? item.id : '');
  };
  return <section className="biz-page inbox-view">
    <div className="page-heading">
      <div className="page-intro"><h1>消息通知</h1><p>{session.systemPreview ? '只读预览，不会更改消息的已读状态。' : session.role === 'teacher' || session.role === 'advisor'
        ? '查收重要业务提醒，查看与本人任务相关的问题协同。' : publishing ? '仅本部门 · 按身份发送并保留发布记录' : '查看当前身份的业务提醒，已读状态会同步到账号。'}</p></div>
      <div className="inbox-tools">
        {canPublish && <button type="button" className={publishing ? 'button outline' : 'biz-primary'} onClick={() => setPublishing(!publishing)}>
          {publishing ? '返回收件箱' : session.systemPreview ? '公告记录' : '发布公告'}
        </button>}
        {!publishing && <button type="button" className="button outline" onClick={() => void query.refetch()} disabled={query.isFetching}>刷新</button>}
      </div>
    </div>
    {publishing ? <Suspense fallback={<Loading>正在读取公告…</Loading>}><Announcements /></Suspense> : <>
    {error != null && <Failure error={error} />}
    <QueryState query={query}>{page => <>
      <div className="inbox-section"><h2>重要消息通知</h2><span>本页 {page.items.filter(n => !n.readAt).length} 条未读</span></div>
      <div className="inbox-columns">
        <section className="panel inbox-list" aria-label="我的收件箱">
          <div className="inbox-filters">
            <input type="search" aria-label="搜索本页通知" placeholder="搜索消息" value={search} onChange={e => setSearch(e.target.value)} />
            <input type="date" aria-label="本页接收日期" value={day} onChange={e => setDay(e.target.value)} />
          </div>
          <div className="biz-tabs" aria-label="本页通知状态">{noticeFilters.map(status =>
            <button key={status} type="button" aria-pressed={filter === status} onClick={() => setFilter(status)}>{status}</button>)}
          </div>
          {visible?.length ? <div className="inbox-rows"><table>
            <caption className="sr-only">按接收时间从新到旧排列的通知</caption>
            <thead className="sr-only"><tr><th>通知与时间</th><th>状态</th><th>操作</th></tr></thead>
            <tbody>{visible.map(item => <tr key={item.id} aria-selected={current?.id === item.id} onClick={event => {
              if (event.target instanceof Element && !event.target.closest('button,a')) selectMessage(item);
            }}>
              <td>
                {isReminder(item)
                  ? <button className="text-action notice-title" type="button" onClick={() => selectMessage(item)}>查看交付催办</button>
                  : <NoticeTitle item={item} onSelect={() => selectMessage(item)} />}
                <button type="button" className="inbox-preview" aria-pressed={current?.id === item.id} onClick={() => selectMessage(item)}>
                  <span className="sr-only">查看{label[item.kind] ?? '业务通知'}详情 </span><NoticeTime at={item.createdAt} />
                </button>
              </td>
              <td><span className={item.readAt ? 'badge' : 'badge unread'}>{item.readAt ? '已读' : '未读'}</span></td>
              <td>{!session.systemPreview && !item.readAt && <button className="text-action" type="button" disabled={saving} onClick={event => { event.stopPropagation(); mark(item.id); }}>标为已读</button>}</td>
            </tr>)}</tbody>
          </table></div> : <Empty title={page.items.length ? '本页没有匹配的通知' : cursor ? '没有更早的通知' : '暂无消息'}>
            {page.items.length ? '请调整关键词或切换通知状态。' : '有新业务进展时，通知会出现在这里。'}
          </Empty>}
        </section>
        <section className="panel inbox-message" aria-label="通知详情">
          <div className="panel-heading"><h2>通知详情</h2>{current?.readAt && <small>已读 · <NoticeTime at={current.readAt} /></small>}</div>
          {current?.kind === 'department.announcement'
            ? <Suspense fallback={<Loading>正在读取公告…</Loading>}><ReceivedAnnouncement id={current.resourceId} /></Suspense>
            : current ? <>
            <div className="inbox-author"><span className="portal-avatar" aria-hidden="true">通</span>
              <div><strong>{label[current.kind] ?? '业务通知'}</strong><NoticeTime at={current.createdAt} /></div>
            </div>
            <div className="inbox-copy">
              {isReminder(current)
                ? openedReminder === current.id ? <ReminderBody id={current.resourceId} /> : <p>请选择左侧的交付催办查看正文。</p>
                : <><p>{explanation[current.kind] ?? label[current.kind] ?? '业务通知'}</p>
                  {to && <PageLink to={to}>打开相关业务 →</PageLink>}</>}
              <NoticeTime at={current.createdAt} />
            </div>
          </> : <p className="biz-note">这里将显示选中的通知。</p>}
        </section>
      </div>
      {(cursor || page.nextCursor) && <nav aria-label="消息分页" className="pager inbox-pages">
        {cursor && <Link to="/inbox" search={{}}>返回最新通知</Link>}
        {page.nextCursor && <Link to="/inbox" search={{cursor: page.nextCursor}}>查看更早通知</Link>}
      </nav>}
    </>}</QueryState>
    {(session.role === 'teacher' || session.role === 'advisor') &&
      <Suspense fallback={<Loading>正在读取问题协同…</Loading>}><Collaborations embedded /></Suspense>}
    </>}
  </section>;
}

export function Inbox({ cursor, notice }: { cursor?: string; notice?: string }) {
  const query = useNotices(cursor);
  const queries = useQueryClient();
  const { api, session } = useWorkspace();
  const mark = useMutation({ mutationFn: async (id: string) => {
    const result = await api.PUT('/me/notifications/{id}/read', { params: { path: { id } } });
    if (result.error) throw new ApiFailure(result.response.status, result.error);
    if (!result.response.ok) throw new Error('标记未完成');
  }, onSuccess: () => queries.invalidateQueries({ queryKey: ['inbox'] }) });
  if (workspaceAvailable(session)) return <NotificationDesk key={`${cursor}:${notice}`} query={query} cursor={cursor} notice={notice} mark={mark.mutate} saving={mark.isPending} error={mark.error} />;
  return <>
    <div className="page-intro"><p className="eyebrow">消息中心</p><h1>消息通知</h1><p>只显示当前身份可接收的通知，已读状态保存到账号。</p></div>
    <section className="panel" aria-label="我的收件箱">
      <div className="panel-heading"><h2>我的收件箱</h2><button className="button outline" onClick={() => void query.refetch()} disabled={query.isFetching}>刷新</button></div>
      {mark.isError && <Failure error={mark.error} />}
      {query.isPending ? <Loading>正在读取通知…</Loading> : query.isError ? <Failure error={query.error} retry={() => void query.refetch()} /> : <>
        {query.data.items.length ? <div className="table-scroll"><table><caption className="sr-only">按接收时间从新到旧排列的通知</caption><thead><tr><th scope="col">通知</th><th scope="col">收到时间</th><th scope="col">状态</th><th scope="col">操作</th></tr></thead><tbody>
          {query.data.items.map(item => <tr key={item.id}>
            <td><NoticeTitle item={item} /></td><td><NoticeTime at={item.createdAt} /></td>
            <td><span className={item.readAt ? 'badge' : 'badge unread'}>{item.readAt ? '已读' : '未读'}</span></td>
            <td>{item.readAt ? <span aria-label="无需操作">—</span> : <button className="text-action" type="button" disabled={mark.isPending} onClick={() => mark.mutate(item.id)}>标为已读</button>}</td>
          </tr>)}
        </tbody></table></div> : <Empty title={cursor ? '没有更早的通知' : '暂无消息'}>新通知将在任务或资料发生变化后送达。</Empty>}
        {(cursor || query.data.nextCursor) && <nav aria-label="消息分页" className="pager">
          {cursor && <Link to="/inbox" search={{}}>返回最新通知</Link>}
          {query.data.nextCursor && <Link to="/inbox" search={{ cursor: query.data.nextCursor }}>查看更早通知</Link>}
        </nav>}
      </>}
    </section>
  </>;
}
