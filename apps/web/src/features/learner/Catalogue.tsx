import { useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useLocation } from '@tanstack/react-router';
import { TeachingDialog } from '../teaching/common';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle, Pager, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { ProtectedReader } from '../publishing/ProtectedReader';
import { Apply } from './Applications';
import { label, learnerKey, Stamp, useLearnerWrite, useResults, type StudentSchema } from './shared';
import admissions from './admissions.webp';

const kinds = ['summer_camp', 'pre_admission', 'lecture', 'material'];
const folderNames = { catalogue: '全部资讯', follows: '我的关注', lectures: '讲座订阅' } as const;
type Folder = keyof typeof folderNames;
type Filters = { topic?: string; school?: string; kind?: string; from?: string; until?: string };
type Item = StudentSchema['B5CPreview'];
const pageSize = 12;
const isOpportunity = (item: Item) => item.kind === 'summer_camp' || item.kind === 'pre_admission';
function FiltersForm({ set }: { set: (filters: Filters) => void }) {
  const [error, setError] = useState('');
  function apply(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); const form = new FormData(e.currentTarget);
    const value = (key: string) => String(form.get(key) ?? '').trim() || undefined;
    const from = value('from'), until = value('until');
    if (from && until && new Date(from) >= new Date(until)) { setError('截止时间必须晚于起始时间。'); return; }
    setError(''); set({ topic: value('topic'), school: value('school'), kind: value('kind'), from: from ? new Date(from).toISOString() : undefined, until: until ? new Date(until).toISOString() : undefined });
  }
  return <form onSubmit={apply} onReset={() => { setError(''); set({}); }}>
    <div className="news-filters">
      <label className="biz-field">类别<select name="kind" defaultValue=""><option value="">全部类别</option>{kinds.map(k => <option key={k} value={k}>{label(k)}</option>)}</select></label>
      <label className="biz-field">专业<input name="topic" placeholder="完整专业名称" /></label><label className="biz-field">院校<input name="school" placeholder="完整院校名称" /></label>
      <label className="biz-field">起始时间<input name="from" type="datetime-local" /></label><label className="biz-field">截止时间<input name="until" type="datetime-local" /></label>
      <button className="biz-primary">应用筛选</button><button type="reset" className="button outline">清除筛选</button>
    </div>
    <p className="biz-note">按本地时区筛选报名截止或讲座开始时间，含起始时间，不含截止时间。</p>{error && <p role="alert">{error}</p>}
  </form>;
}
function Reminder({ item, enabled }: { item: Item; enabled: boolean }) {
  const { api } = useWorkspace();
  const lecture = item.kind === 'lecture';
  const change = useLearnerWrite(async (enable: boolean) => {
    const opts = { params: { path: { id: item.id } }, body: { enabled: enable } };
    const saved = lecture ? dataOrThrow(await api.PUT('/student/me/lecture-subscriptions/{id}', opts)) : dataOrThrow(await api.PUT('/student/me/opportunity-follows/{id}', opts));
    return saved.enabled ? (lecture ? '已加入讲座订阅。' : '已加入我的关注。') : (lecture ? '已取消订阅。' : '已取消关注。');
  });
  return <div><button type="button" className={lecture && !enabled ? 'biz-primary' : 'text-action'} disabled={change.locked} onClick={() => change.submit(!enabled)}>{lecture ? enabled ? '取消订阅' : '订阅讲座' : enabled ? '取消关注' : '关注资讯'}</button>{change.feedback}</div>;
}

function usePublications(folder: Folder, filters: Filters, cursor?: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...learnerKey, 'publications', folder, folder === 'catalogue' ? filters : null, cursor],
    queryFn: async ({ signal }) => {
      const query = { cursor, limit: pageSize + 1 };
      if (folder === 'catalogue') return dataOrThrow(await api.GET('/opportunities', { params: { query: { ...filters, ...query } }, signal }));
      const endpoint = folder === 'lectures' ? '/student/me/lecture-subscriptions' : '/student/me/opportunity-follows';
      return dataOrThrow(await api.GET(endpoint, { params: { query }, signal }));
    } });
}

// The two subscription collections use the catalogue's ascending UUID cursor, not display order.
function useTracked(visible?: Item[], cursor?: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...learnerKey, 'tracked-on-page', cursor, visible?.map(i => i.id)], enabled: !!visible?.length,
    queryFn: async ({ signal }) => {
      const selections = await Promise.all((['opportunities', 'lectures'] as const).map(async group => {
        const relevant = (visible ?? []).filter(i => group === 'lectures' ? i.kind === 'lecture' : isOpportunity(i));
        const last = relevant.at(-1);
        if (!last) return [];
        const wanted = new Set(relevant.map(i => i.id));
        const matches: string[] = [];
        const path = group === 'lectures' ? '/student/me/lecture-subscriptions' : '/student/me/opportunity-follows';
        let after = cursor;
        for (;;) {
          const batch = dataOrThrow(await api.GET(path, { params: { query: { cursor: after, limit: 100 } }, signal }));
          for (const item of batch) if (wanted.has(item.id)) matches.push(item.id);
          after = batch.at(-1)?.id;
          if (batch.length < 100 || !after || after >= last.id) return matches;
        }
      }));
      return selections.flat();
    } });
}

const sortOptions = { topic: '按专业划分', school: '按院校划分', deadline: '按时间划分' } as const;
export function HomePublications() {
  const publications = usePublications('catalogue', {});
  const [order, setOrder] = useState<keyof typeof sortOptions>('topic');
  const visible = publications.data?.slice(0, pageSize);
  const tracked = useTracked(visible);
  const news = visible?.filter(isOpportunity).sort((a,b) => (a[order] ?? '\uffff').localeCompare(b[order] ?? '\uffff', 'zh-CN'));
  const lecture = visible?.find(item => item.kind === 'lecture');
  return <>
    <Panel title="夏令营与预推免资讯" actions={<PageLink to="/student/admissions#follows">我关注的招生资讯 →</PageLink>}>
      <div className="news-order">{(Object.keys(sortOptions) as (keyof typeof sortOptions)[]).map(key => <button type="button" key={key} aria-pressed={order === key} onClick={() => setOrder(key)}>{sortOptions[key]}</button>)}</div>
      <QueryState query={publications}>{() => news?.length ? <ul className="student-news">{news.slice(0,3).map(item => <li key={item.id}>
        <span>{label(item.kind)}</span><div><strong>{item.title}</strong><small>{[item.school, item.topic, item.deadline && `截止 ${item.deadline.slice(0,10)}`].filter(Boolean).join(' · ')}</small></div>
        <QueryState query={tracked}>{ids => <Reminder item={item} enabled={ids.includes(item.id)} />}</QueryState>
      </li>)}</ul> : <p className="biz-note">当前推荐中暂无招生资讯。</p>}</QueryState>
    </Panel>
    <div className="student-side">
      <Panel title="当前讲座资讯" actions={<PageLink to="/student/admissions">查看更多 →</PageLink>}>
        <QueryState query={publications}>{() => lecture ? <>
          <strong>{lecture.title}</strong><p className="biz-note">{lecture.deadline ? <Stamp value={lecture.deadline} /> : '时间待发布'}</p>
          <QueryState query={tracked}>{ids => <Reminder item={lecture} enabled={ids.includes(lecture.id)} />}</QueryState>
        </> : <p className="biz-note">当前推荐中暂无讲座。</p>}</QueryState>
      </Panel>
      <Panel title="资料库">
        {['lecture', 'skills', 'text'].map(k => <PageLink key={k} className="student-library-link" to={`/student/resources#${k}`}>{label(k)}<span>查看开放资料 →</span></PageLink>)}
      </Panel>
    </div>
  </>;
}

export function LectureCards() {
  const query = usePublications('catalogue', { kind: 'lecture' });
  const lectures = query.data?.slice(0, 2);
  const tracked = useTracked(lectures);
  return <Panel title="当前讲座资讯" actions={<PageLink to="/student/admissions#lectures">我的订阅 →</PageLink>}>
    <QueryState query={query}>{() => lectures?.length ? <div className="lecture-pair">
      {lectures.map(item => <article key={item.id}>
        <div><h3>{item.title}</h3><small>{item.deadline ? <Stamp value={item.deadline} /> : '时间待发布'}</small></div>
        <QueryState query={tracked}>{ids => <Reminder item={item} enabled={ids.includes(item.id)} />}</QueryState>
        <p>{item.preview}</p>
      </article>)}
    </div> : <p className="biz-note">暂无已发布的讲座。<PageLink to="/student/admissions">查看其他资讯 →</PageLink></p>}</QueryState>
  </Panel>;
}

function NewsColumn({ title, items, order, onSelect }: {
  title: string; items: Item[]; order: 'school' | 'topic' | 'deadline'; onSelect: (id: string) => void;
}) {
  // Display order is local to each index. Never mutate the server's cursor order.
  const rows = [...items].sort((a,b) => (a[order] || '\uffff').localeCompare(b[order] || '\uffff', 'zh-CN'));
  return <section className="panel" aria-label={title}>
    <div className="panel-heading"><h2>{title}</h2><small>本页 {items.length} 条</small></div>
    {rows.map(item => <button type="button" className="news-item" key={item.id} onClick={() => onSelect(item.id)}>
      <span>{order === 'school' ? item.school : item.topic || item.school}</span>
      <span><strong>{item.title}</strong>
        <small>{item.deadline && <>{item.kind === 'lecture' ? '开始' : '截止'}：<Stamp value={item.deadline} /> · </>}
          {order === 'school' ? item.topic : item.school}</small>
      </span>
      <span className="badge" data-tone="blue">{label(item.kind)}</span>
    </button>)}
  </section>;
}

function OpportunityActions({ id }: { id: string }) {
  const results = useResults();
  return <QueryState query={results}>{r => <Apply id={id} results={r} />}</QueryState>;
}

export function Catalogue() {
  const hash = useLocation({select: l => l.hash});
  const [folder, setFolder] = useState<Folder>(hash === 'follows' || hash === 'lectures' ? hash : 'catalogue');
  const [filtering, setFiltering] = useState(false);
  const [filters, setFilters] = useState<Filters>({});
  const [cursor, setCursor] = useState<string>();
  const [selectedId, select] = useState('');
  const publications = usePublications(folder, filters, cursor);
  const visible = publications.data?.slice(0, pageSize);
  const selected = visible?.find(i => i.id === selectedId);
  const tracked = useTracked(folder === 'catalogue' && selected ? visible : undefined, cursor);
  const activeFilter = Object.values(filters).some(Boolean);
  return <>
    <div className="page-heading admissions-heading">
      <PageTitle title="夏令营与预推免资讯">查看已发布的招生资讯，具体要求以相关院校官网为准。</PageTitle>
      <div className="news-order" role="group" aria-label="资讯范围">
        {(Object.keys(folderNames) as Folder[]).map(key => <button key={key} type="button" aria-pressed={folder === key} onClick={() => {
          if (key !== folder) { setFolder(key); setFilters({}); setFiltering(false); setCursor(undefined); select(''); }
        }}>{folderNames[key]}</button>)}
        {folder === 'catalogue' && <button type="button" aria-expanded={filtering} onClick={() => setFiltering(!filtering)}>{activeFilter ? '已筛选 · 修改' : '筛选资讯'}</button>}
        <PageLink to="/student/applications">我的投递 →</PageLink>
      </div>
    </div>
    {folder === 'catalogue' && <section className="panel catalogue-filter" hidden={!filtering}>
      <FiltersForm set={f => { setFilters(f); setCursor(undefined); select(''); }} />
    </section>}
    <div className="admissions-art"><img src={admissions} width="1143" height="203" alt="招生信息 Admissions" /></div>
    <QueryState query={publications}>{items => {
      const opportunities = visible?.filter(isOpportunity) ?? [];
      const extras = visible?.filter(i => !isOpportunity(i)) ?? [];
      return <>
        {!items.length && <Empty title="暂无符合条件的已发布资讯">可切换资讯范围或调整筛选条件。</Empty>}
        {opportunities.length > 0 && <div className="catalogue-news">
          <NewsColumn title="专业资讯通知" items={opportunities} order="topic" onSelect={select} />
          <NewsColumn title="院校资讯通知" items={opportunities} order="school" onSelect={select} />
        </div>}
        {extras.length > 0 && <NewsColumn title="讲座与资料" items={extras} order="deadline" onSelect={select} />}
        <Pager cursor={cursor} next={items.length > pageSize ? visible?.at(-1)?.id : undefined} onChange={setCursor} />
        {selected && <TeachingDialog title={label(selected.kind)} onDismiss={() => select('')}>
          <article className="publication-detail" key={`${selected.id}/${selected.revision}`}>
            <h2>{selected.title}</h2>
            <p>{[selected.school, selected.topic].filter(Boolean).join(' · ')}</p>
            {selected.deadline && <small>{selected.kind === 'lecture' ? '开始时间' : '截止时间'}：<Stamp value={selected.deadline} /></small>}
            <p>版次 {selected.revision} · {selected.preview}</p>
            {(isOpportunity(selected) || selected.kind === 'lecture') && (folder === 'catalogue'
              ? <QueryState query={tracked}>{ids => <Reminder item={selected} enabled={ids.includes(selected.id)} />}</QueryState>
              : <Reminder item={selected} enabled />)}
            <ProtectedReader id={selected.id} readLabel="查看全文" downloadLabel="下载资讯附件" />
            {isOpportunity(selected) && <OpportunityActions id={selected.id} />}
          </article>
        </TeachingDialog>}
      </>;
    }}</QueryState>
  </>;
}
