import { useMemo, useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Panel, QueryState } from '../../ui/Business';
import { Metrics, Notice } from '../../ui/Design';
import { RecentNotices } from '../inbox/Inbox';
import { Registration } from './Registration';
import { clock, PublishedLink, SignedBadge, usePublications, useReferrals } from './records';
import './blogger.css';

const date = new Intl.DateTimeFormat('sv-SE', { month: '2-digit', day: '2-digit' });
const promotionsPath = '/blogger/promotions';
const leadsPath = '/blogger/leads';

export default function BloggerHome() {
  const { session } = useWorkspace();
  const [receipt, setReceipt] = useState('');
  const posts = usePublications();
  const leads = useReferrals();
  const now = new Date();
  const month = new Date(now.getFullYear(), now.getMonth(), 1).getTime();
  const nextMonth = new Date(now.getFullYear(), now.getMonth() + 1, 1).getTime();
  const summary = useMemo(() => {
    let published = 0, acquired = 0, signed = 0;
    for (const row of posts.data?.rows ?? []) {
      if (row.time < month) break;
      if (row.post && row.time < nextMonth) published++;
    }
    for (const lead of leads.data ?? []) {
      if (lead.signed) signed++;
      const time = Date.parse(lead.groupedAt);
      if (time >= month && time < nextMonth) acquired++;
    }
    return { published, acquired, signed };
  }, [posts.data, leads.data, month, nextMonth]);
  const hour = now.getHours();
  const greeting = hour < 6 ? '你好' : hour < 12 ? '早上好' : hour < 18 ? '下午好' : '晚上好';
  return <div className="biz-page blogger-home">
    <PageTitle title="博主工作台">欢迎回来，{session.displayName}。记录好内容，也看见每一次转化。</PageTitle>
    <div className="blogger-profile">
      <span aria-hidden="true" className="portal-avatar">{Array.from(session.displayName).slice(-2).join('')}</span>
      <div><strong>{greeting}，{session.displayName}</strong><span className="badge" data-tone="blue">博主</span>
        <small>当前部门：{session.departmentName}</small></div>
    </div>
    <Metrics items={[
      { label: '宣发数', value: posts.data?.rows.length ?? '—', note: posts.data && `本月已发布 ${summary.published} 条`, to: promotionsPath },
      { label: '获客数', value: leads.data?.length ?? '—', note: leads.data && `本月新增 ${summary.acquired} 人`, to: leadsPath },
      { label: '签单数', value: leads.data ? summary.signed : '—', note: '按销售端签单状态统计', to: leadsPath },
      { label: '签单率', value: leads.data?.length ? `${(100 * summary.signed / leads.data.length).toFixed(1)}%` : '—', note: '已签单获客数 / 获客数', tone: 'primary', to: leadsPath },
    ]} />
    {receipt && <p role="status" className="blogger-receipt">{receipt}</p>}
    <div className="blogger-columns">
      <div className="blogger-column">
        <Panel title="把好内容记录下来" actions={<small>图文 / 视频</small>}>
          <Registration promotion onSaved={setReceipt} />
        </Panel>
        <Panel title="最近宣发" actions={<PageLink to={promotionsPath}>全部宣发 →</PageLink>}>
          <QueryState query={posts}>{data => data.rows.length ? <div className="table-scroll">
            <table aria-label="最近宣发"><thead><tr><th scope="col">选题 / 账号</th><th scope="col">日期</th><th scope="col">状态</th></tr></thead>
              <tbody>{data.rows.slice(0, 5).map(({ post, draft, date: stamp, time }) => <tr key={draft?.id ?? post?.id}>
                <th scope="row">{post ? <PublishedLink url={post.url} label={draft?.topic ?? `${post.platform} · ${post.account}`} />
                  : <PageLink to={promotionsPath}>{draft?.topic}</PageLink>}</th>
                <td><time dateTime={stamp} title={clock.format(time)}>{date.format(time)}</time></td>
                <td><span className="badge" data-tone={post ? 'blue' : undefined}>{post ? '已发布' : '草稿'}</span></td>
              </tr>)}</tbody>
            </table>
          </div> : <p className="biz-note">暂无宣发，登记已发布的链接后可在这里查看。</p>}</QueryState>
        </Panel>
      </div>
      <div className="blogger-column">
        <Panel title="每一次连接都值得记录" actions={<small>新线索 / 签单</small>}>
          <Registration promotion={false} onSaved={setReceipt} />
        </Panel>
        <Panel title="最近获客" actions={<PageLink to={leadsPath}>全部获客 →</PageLink>}>
          <QueryState query={leads}>{data => data.length ? <div className="table-scroll">
            <table aria-label="最近获客"><thead><tr>{['微信名', '方向', '签单', '单价'].map(t => <th scope="col" key={t}>{t}</th>)}</tr></thead>
              <tbody>{data.slice(0, 5).map(item => <tr key={item.id}>
                <th scope="row">{item.wechatName}</th><td>{item.direction}</td><td><SignedBadge signed={item.signed} /></td><td>{item.unitPrice} {item.currency}</td>
              </tr>)}</tbody>
            </table>
          </div> : <p className="biz-note">暂无获客，登记后按拉群时间展示。</p>}</QueryState>
        </Panel>
      </div>
    </div>
    <Notice tone="info">个人权限：仅可查看本人在当前部门的宣发、获客与签单状态，其他博主数据不可见。</Notice>
    <Panel title="最近通知" actions={<PageLink to="/inbox">查看全部通知</PageLink>}><RecentNotices /></Panel>
  </div>;
}
