import { lazy } from 'react';
import { useQuery } from '@tanstack/react-query';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, Panel, QueryState } from '../../ui/Business';
import { RecentNotices } from '../inbox/Inbox';
import AcademicHome from '../academic/AcademicHome';
import './business.css';

const SalesLeads = lazy(() => import('../sales/SalesLeads').then(m => ({ default: m.SalesLeads })));
const BloggerHome = lazy(() => import('../blogger/BloggerHome'));
const Teaching = lazy(() => import('../teaching'));
const Payroll = lazy(() => import('../payroll'));
const Finance = lazy(() => import('../finance'));
const Learner = lazy(() => import('../learner'));

function Summary({ role }: { role: 'editor' | 'guest' }) {
  const { api, session } = useWorkspace();
  const query = useQuery({ queryKey: ['portal', 'home', role], queryFn: async ({ signal }) => {
    const params = { query: { limit: 5 } };
    if (role === 'editor') {
      const items = dataOrThrow(await api.GET('/editorial/candidates', { params, signal }));
      return { title: '近期采集候选', cards: items.map(c => ({ label: c.title, value: c.school, note: `版本 ${c.version}`, to: '/content/reviews' })) };
    }
    const items = dataOrThrow(await api.GET('/guest/entitlements', { params, signal }));
    if (items.length) {
      return { title: '近期获授权益', cards: items.map(e => ({ label: '资源访问权益', value: e.revoked ? '已撤销' : `至 ${e.endsAt.slice(0,10)}`, note: '', to: '/guest/entitlements' })) };
    }
    const offers = dataOrThrow(await api.GET('/guest/offers', { params, signal }));
    return { title: '可购权益', cards: offers.map(o => ({
      label: o.title, value: `${o.resources.length} 项内容`, note: '查看商品详情', to: '/guest/offers',
    })) };
  } });
  return <>
    <div className="page-intro"><h1>{roleLabel(role)}工作台</h1><p>{session.departmentName} · {session.displayName}</p></div>
    <section className="home-metrics">
      <QueryState query={query}>{({ title, cards }) => <>
        <h2>{title}</h2>
        {cards.length ? <div className="biz-cards">{cards.map((card,i) =>
          <PageLink className="biz-card" key={`${card.to}:${i}`} to={card.to}>
            <span>{card.label}</span><strong>{card.value}</strong>{card.note && <small>{card.note}</small>}
          </PageLink>)}</div> : <p className="biz-note">{role === 'guest' ? '暂无可购商品。' : '暂无采集候选。'}</p>}
      </>}</QueryState>
    </section>
    <Panel title="最近通知" actions={<PageLink to="/inbox">查看全部通知</PageLink>}><RecentNotices /></Panel>
  </>;
}

// Use the same live projections and actions on entry as on the corresponding deep links.
export default function HomeSignals() {
  const { session: { role } } = useWorkspace();
  switch (role) {
    case 'academic': return <AcademicHome />;
    case 'sales': return <SalesLeads search={{}} />;
    case 'blogger': return <BloggerHome />;
    case 'advisor': return <Teaching screen="roster" />;
    case 'teacher': return <Teaching screen="tasks" />;
    case 'director': return <Finance screen="operations" />;
    case 'finance': return <Payroll screen="settlements" />;
    case 'student': return <Learner screen="dashboard" />;
    case 'guest': case 'editor': return <Summary role={role} />;
  }
}
