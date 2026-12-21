import { useMutation, useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { Empty, Loading } from '../../ui/Feedback';
import { Price } from '../publishing/Rights';
import type { AdminRequest } from './EntryEditor';
import styles from './DirectEntry.module.css';

type Resource = { id: string; title: string; school: string; topic: string };
type Offer = {
  id: string; product: string; version: number; title: string; amount: number; currency: string;
  durationSeconds: number; available: boolean; approval: string; resources: Pick<Resource,'id'|'title'>[];
};

function usePage<T>(request: AdminRequest, section: 'offers' | 'offerResources') {
  const [input, setInput] = useState('');
  const [query, setQuery] = useState('');
  const [offset, setOffset] = useState(0);
  const result = useQuery({ queryKey: ['system', section, query, offset], gcTime: 0, retry: false,
    queryFn: async (): Promise<T[]> => {
      const params = new URLSearchParams({ offset: String(offset) });
      if (query) params.set('q', query);
      return (await request(`admin/${section}?${params}`)).json();
    },
  });
  const search = <form className={styles.search} role="search" onSubmit={e => { e.preventDefault(); setQuery(input.trim()); setOffset(0); }}>
    <input type="search" aria-label="关键词" placeholder={section === 'offers' ? '商品名称或编码' : '资源标题、学校或专业'} maxLength={120} value={input} onChange={e => setInput(e.target.value)} />
    <button className="button outline">查询</button>
  </form>;
  const feedback = result.isPending ? <Loading /> : result.isError ? <div className="error-panel" role="alert">{result.error.message}
    <button type="button" className="button outline" onClick={() => void result.refetch()}>重新加载</button></div> : null;
  const more = (result.data?.length ?? 0) > 30;
  const pager = (offset > 0 || more) && <nav className={styles.pager} aria-label="分页">
    <button type="button" disabled={!offset} onClick={() => setOffset(offset - 30)}>上一页</button>第 {offset / 30 + 1} 页
    <button type="button" disabled={!more} onClick={() => setOffset(offset + 30)}>下一页</button>
  </nav>;
  return { rows: result.isSuccess ? result.data.slice(0, 30) : [], search, feedback, pager };
}

function Register({ request, close }: {request: AdminRequest; close: (receipt?: string) => void}) {
  const [items, setItems] = useState<Resource[]>([]);
  const { rows, search, feedback, pager } = usePage<Resource>(request, 'offerResources');
  const save = useMutation({retry: false, mutationFn: async (form: FormData) => {
    const data = { product: String(form.get('product')).trim(), title: String(form.get('title')).trim(),
      version: Number(form.get('version')), currency: String(form.get('currency')).toLowerCase(), amount: Number(form.get('amount')),
      durationDays: Number(form.get('days')), refundPolicy: form.get('refundPolicy'), approval: String(form.get('approval')).trim(),
      resources: items.map(r => r.id) };
    await request('admin/offer', JSON.stringify({data}));
    close(`${data.product} · 版本 ${data.version} 已登记，尚未上架。`);
  }});
  return <>
    <div className={styles.toolbar}><h2>登记商品版本</h2><button type="button" className="text-action" disabled={save.isPending} onClick={() => close()}>返回商品列表</button></div>
    <p className={styles.context}>只登记已核准的报价，不能直接上架或扣款。调价、变更期限或更换内容须使用新版本，不影响历史订单。</p>
    <div className={styles.student}>
      <div><h3>选择付费资源</h3><p className={styles.note}>仅列出已发布且对游客只开放预览的内容。跨页选择保留，最多 100 项。</p></div>
      <div>{search}{feedback || (rows.length ? rows.map(r => <label key={r.id} className={styles.plan}>
        <span>{r.title} <small>{r.school} · {r.topic}</small></span>
        <input type="checkbox" checked={items.some(i => i.id === r.id)} disabled={save.isPending || (items.length >= 100 && !items.some(i => i.id === r.id))}
          onChange={e => setItems(e.target.checked ? [...items, r] : items.filter(i => i.id !== r.id))} />
      </label>) : <Empty title="没有可选资源">请调整关键词，或由内容审核人员先发布公开预览。</Empty>)}{pager}</div>
    </div>
    <form className={styles.student} onSubmit={e => {e.preventDefault(); if (items.length && !save.isPending) save.mutate(new FormData(e.currentTarget));}}>
      <div><h3>定价与范围</h3><p className={styles.note}>已选 {items.length} 项</p>
        {items.map(r => <p key={r.id}>{r.title} <button type="button" className="text-action" disabled={save.isPending} onClick={() => setItems(items.filter(i => i.id !== r.id))}>移除</button></p>)}
      </div>
      <fieldset className={styles.fields} disabled={save.isPending}>
        <label>商品名称<input name="title" required maxLength={128} /></label>
        <label>商品编码<input name="product" required maxLength={64} pattern="[A-Za-z0-9][A-Za-z0-9_.\-]*" placeholder="字母、数字、点、横线、下划线" /></label>
        <label>版本号<input name="version" type="number" required min={1} max={2147483647} /></label>
        <label>有效期（天）<input name="days" type="number" required min={1} max={24855} /></label>
        <label>币种代码<input name="currency" required maxLength={3} pattern="[A-Za-z]{3}" placeholder="如 CNY" /></label>
        <label>价格（最小货币单位）<input name="amount" required type="number" min={1} max={99999999} placeholder="人民币按分填写" /></label>
        <label className={styles.wide}>审批依据<input name="approval" required maxLength={256} placeholder="核对定价、期限、范围和退款条款的批准件编号" /></label>
        <label className={styles.confirm}><input name="refundPolicy" required type="checkbox" value="revoke_any" />核准条款为：渠道确认任意金额退款后，撤销整单权益。</label>
        {save.isError && <p role="alert" className={styles.warning}>{save.error.message} 请先核对历史版本和操作日志。</p>}
        <div className={styles.footer}><button type="submit" className={styles.primary} disabled={!items.length || save.isPending}>{save.isPending ? '正在登记…' : '登记未上架版本'}</button></div>
      </fieldset>
    </form>
  </>;
}

function History({request, add}: {request: AdminRequest; add: () => void}) {
  const { rows, search, feedback, pager } = usePage<Offer>(request, 'offers');
  return <>
    <div className={styles.toolbar}><h2>游客商品与版本</h2>{search}<button type="button" className={styles.primary} onClick={add}>登记商品版本</button></div>
    <p className={styles.note}>上架须由独立运维复核批准件。实际可售范围还取决于资源发布状态，历史订单沿用下单时的条款。</p>
    {feedback || (rows.length ? rows.map(r => <article className={styles.student} key={r.id}>
      <div><h3>{r.title}</h3><p>{r.product} · 版本 {r.version}</p><span className="badge" data-tone={r.available ? 'green' : 'amber'}>{r.available ? '已上架' : '未上架'}</span></div>
      <div><Price quote={r} /><p className={styles.note}>批准件：{r.approval} · 报价编号：{r.id}</p>
        <details><summary>查看 {r.resources.length} 项资源与条款</summary>
          <p>渠道确认任意退款即撤销整单权益。资源撤下后不可再访问。</p>
          {r.resources.map(item => <p key={item.id}>{item.title || '未发布'} · {item.id}</p>)}
        </details>
      </div>
    </article>) : <Empty title="暂无商品版本">请核对搜索条件，或按批准件登记第一份报价。</Empty>)}{pager}
  </>;
}

export default function OfferDesk({request}: {request: AdminRequest}) {
  const [register, setRegister] = useState(false);
  const [message, setMessage] = useState('');
  return <section className={`${styles.root} ${styles.results}`} aria-label="游客商品">
    {message && <p role="status" className={styles.success}>{message}</p>}
    {register ? <Register request={request} close={text => { setMessage(text ?? ''); setRegister(false); }} />
      : <History request={request} add={() => { setMessage(''); setRegister(true); }} />}
  </section>;
}
