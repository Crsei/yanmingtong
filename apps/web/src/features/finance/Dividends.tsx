import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Metrics, Notice } from '../../ui/Design';
import { Loading } from '../../ui/Feedback';
import { Facts, Grid, limit, nextKey, None, size } from './shared';
import { minor, Status, subtotal } from './Presentation';

// Never render a previous response while the server is rechecking a named grant.
const privateRead = { gcTime: 0, staleTime: 0, refetchOnMount: 'always', refetchOnWindowFocus: 'always', retry: false } as const;
function State({ date }: {date?: string}) {
  return <Status state={date ? 'settled' : 'pending'}>{date ? '已结算' : '未结算'}</Status>;
}

export function Dividends() {
  const { api, session } = useWorkspace();
  const [departmentId, setDepartment] = useState('');
  const [status, setStatus] = useState('');
  const [cursor, setCursor] = useState<string>();
  const query = { departmentId: departmentId || undefined, settled: status ? status === 'settled' : undefined, cursor, limit };
  const q = useQuery({ ...privateRead, queryKey: ['portal', 'dividend-register', session.bindingId, query],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/dividends', { signal, params: { query } })),
  });
  return <>
    <PageTitle eyebrow="独立授权" title="具名分红台账">仅限本人获批范围，访问留痕。分红不计入普通部门账本和经营报表。</PageTitle>
    {q.isFetching ? <Loading>正在核对分红授权…</Loading> : <QueryState query={q}>{d => <>
      <Panel title="授权范围" actions={<span className="badge" data-tone="blue">{d.departments.length} 个部门 · 只读</span>}>
        <div className="biz-toolbar">
          <label className="biz-field money-wide">授权部门<select value={departmentId} onChange={e => { setDepartment(e.target.value); setCursor(undefined); }}>
            <option value="">全部授权部门</option>
            {departmentId && !d.departments.some(p => p.id === departmentId) && <option value={departmentId}>原部门不在当前授权范围</option>}
            {d.departments.map(p => <option key={p.id} value={p.id}>{p.name} · {p.code}</option>)}
          </select></label>
          <label className="biz-field">结算状态<select value={status} onChange={e => { setStatus(e.target.value); setCursor(undefined); }}>
            <option value="">全部状态</option><option value="unsettled">未结算</option><option value="settled">已结算</option>
          </select></label>
          <button className="text-action" disabled={!departmentId && !status && !cursor} onClick={() => { setDepartment(''); setStatus(''); setCursor(undefined); }}>重置筛选</button>
          <button className="button outline money-tail" onClick={() => void q.refetch()}>重新核对授权</button>
        </div>
      </Panel>
      {d.totals.map(t => <Metrics key={t.currency} items={[
        { label: `${t.currency} 分红总额`, value: subtotal(t.currency, minor(t.amount)), note: `符合筛选条件的全部 ${t.count} 笔` },
        { label: '已结算金额', value: subtotal(t.currency, minor(t.settled)), tone: 'green' },
        { label: '未结算金额', value: subtotal(t.currency, minor(t.unsettled)), tone: 'amber' },
      ]} />)}
      <Panel title="分红记录">
        {d.items.length ? <Grid heads={['所属部门', '分红金额', '结算状态', '结算日期', '详情']}>
          {d.items.slice(0, size).map(r => <tr key={r.id}>
            <th scope="row">{r.departmentName}</th><td className="money-value">{subtotal(r.currency, minor(r.amount))}</td>
            <td><State date={r.settledOn} /></td><td>{r.settledOn ?? '—'}</td>
            <td><PageLink to={'/finance/dividends/' + r.id}>查看分红记录</PageLink></td>
          </tr>)}
        </Grid> : <None>{departmentId || status ? '当前筛选范围内没有分红记录，请调整筛选条件。' : '当前授权范围内暂无分红记录。'}</None>}
        <Pager cursor={cursor} next={nextKey(d.items, r => r.id)} onChange={setCursor} />
      </Panel>
    </>}</QueryState>}
  </>;
}

export function Dividend({ id }: {id: string}) {
  const { api, session } = useWorkspace();
  const q = useQuery({ ...privateRead, queryKey: ['portal', 'dividend-detail', session.bindingId, id],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/finance/dividends/{id}', { signal, params: { path: { id } } })),
  });
  return <>
    <div className="page-heading"><PageTitle eyebrow="独立授权" title="分红记录详情" /><PageLink to="/finance/dividends">返回具名分红台账</PageLink></div>
    {q.isFetching ? <Loading>正在核对本笔分红授权…</Loading> : <QueryState query={q}>{r =>
      <Panel title={r.departmentName} actions={<State date={r.settledOn} />}>
        <Facts rows={[["分红金额", subtotal(r.currency, minor(r.amount))], ["结算日期", r.settledOn ?? '尚未结算'], ["线下凭证档号", r.evidenceRef], ["记录编号", r.id]]} />
        <Notice>档号仅用于线下查档，不是附件下载凭据。如有差异，请联系分红经办人核对原始记录。</Notice>
      </Panel>
    }</QueryState>}
  </>;
}
