import { useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useLocation } from '@tanstack/react-router';
import admissions from '../learner/admissions.webp';
import { dataOrThrow } from '../../lib/api';
import { usePublicApi } from '../../lib/public-api';
import { PageTitle, PageLink, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Reader } from './Reader';
import { GuestLinks, kindLabel, Moment, pageParams, pageSize, PublicationPager, type S } from './view';

const catalogues = {publicLectures:['公开讲座','lecture'],publicResources:['公开资料','material'],publicAdmissions:['招生资讯预览','summer_camp']} as const;
function CatalogueNav({ screen }: { screen?: keyof typeof catalogues | 'publicHome' }) {
  return <nav className="biz-actions public-nav" aria-label="公共目录">
    <PageLink to="/public" current={screen === 'publicHome'}>公开首页</PageLink>
    <PageLink to="/public/lectures" current={screen === 'publicLectures'}>公开讲座</PageLink>
    <PageLink to="/public/resources" current={screen === 'publicResources'}>公开资料</PageLink>
    <PageLink to="/public/admissions" current={screen === 'publicAdmissions'}>招生资讯预览</PageLink>
  </nav>;
}
function Metadata({ item }: {item:S['B5CPreview']}) {
  return <p className="biz-note">{kindLabel(item.kind)} · {item.school || '未指定院校'} · {item.topic || '未指定专业'} · 修订 {item.revision}{item.deadline && <> · {item.kind === 'lecture' ? '开始' : '截止'}：<Moment value={item.deadline} /></>}</p>;
}
const sections = [
  ['夏令营资讯', 'summer_camp', '/public/admissions'],
  ['预推免资讯', 'pre_admission', '/public/admissions?kind=pre_admission'],
  ['公开讲座', 'lecture', '/public/lectures'],
  ['公开资料', 'material', '/public/resources'],
] as const;

function HomeSection({section}: {section: typeof sections[number]}) {
  const [title, kind, href] = section;
  const api = usePublicApi();
  const q = useQuery({
    queryKey: ['portal','public','home',kind],
    queryFn: async ({signal}) => dataOrThrow(await api.GET('/public/opportunities', {
      params:{query:{kind,limit:3}}, signal, cache:'no-store',
    })),
  });
  return <Panel title={title} actions={<PageLink to={href}>查看全部{title}</PageLink>}>
    <QueryState query={q}>{rows => rows.length ? <ul className="public-highlights">
      {rows.map(item => <li key={item.id}>
        <PageLink to={`/public/items/${item.id}`}>{item.title}</PageLink>
        <p>{[item.school,item.topic].filter(Boolean).join(' · ')}</p>
        {item.deadline && <p>{kind === 'lecture' ? '开始' : '截止'}：<Moment value={item.deadline}/></p>}
      </li>)}
    </ul> : <p className="biz-note">暂无已发布的{title}。</p>}</QueryState>
  </Panel>;
}

export function PublicHome() {
  return <div className="biz-page public-home">
    <PageTitle title="公开内容与招生资讯">无需登录即可浏览公开讲座、资料和招生摘录。报名安排请以院校通知为准。</PageTitle>
    <CatalogueNav screen="publicHome"/>
    <PageLink className="public-hero" to="/public/admissions"><img src={admissions} alt="浏览夏令营与预推免招生信息" width="1143" height="203"/></PageLink>
    <div className="public-sections">{sections.map(section => <HomeSection key={section[1]} section={section}/>)}</div>
    <GuestLinks/>
  </div>;
}

export function PublicCatalogue({screen}: {screen:keyof typeof catalogues}) {
  const kind = useLocation({select: s => s.search.kind});
  const [title,defaultKind] = catalogues[screen];
  const initialKind = screen === 'publicAdmissions' && kind === 'pre_admission' ? kind : defaultKind;
  return <Catalogue key={initialKind} screen={screen} title={title} initialKind={initialKind}/>;
}

function Catalogue({screen,title,initialKind}: {screen:keyof typeof catalogues; title:string; initialKind:string}) {
  const api = usePublicApi();
  const initial = { school:'', topic:'', kind:String(initialKind), from:'', until:'' };
  const [filters,setFilters] = useState(initial);
  const filtered = filters.school || filters.topic || filters.from || filters.until || filters.kind !== initialKind;
  const [cursor,setCursor] = useState<string>();
  const [dateError,setDateError] = useState('');
  const q = useQuery({queryKey:['portal','public','catalogue',filters,cursor], staleTime:0, queryFn:async ({signal}) => dataOrThrow(await api.GET('/public/opportunities',{params:{query:{...pageParams(cursor), school:filters.school || undefined, topic:filters.topic || undefined,kind:filters.kind,from:filters.from || undefined,until:filters.until || undefined}},signal,cache:'no-store'}))});
  function filter(e:FormEvent<HTMLFormElement>) {
    e.preventDefault(); const data = new FormData(e.currentTarget);
    const text = (k:string) => String(data.get(k) ?? '').trim();
    const iso = (k:string) => text(k) ? new Date(text(k)).toISOString() : '';
    const from=iso('from'),until=iso('until');
    if (from && until && until <= from) {
      setDateError('结束时间必须晚于开始时间。');
      e.currentTarget.querySelector<HTMLInputElement>('input[name=until]')?.focus();
      return;
    }
    setDateError('');setFilters({school:text('school'),topic:text('topic'),kind:text('kind') || initialKind,from,until});setCursor(undefined);
  }
  return <div className="biz-page"><PageTitle eyebrow="研明通 / 公共目录" title={title}>这里只展示已获准发布的摘录。完整内容与附件按当前出版版本单独核验。</PageTitle>
    <CatalogueNav screen={screen}/><Panel title="筛选公开内容"><form onSubmit={filter} className="biz-fields"
      onReset={() => { setDateError(''); setFilters(initial); setCursor(undefined); }}>
      {screen === 'publicAdmissions' && <label className="biz-field">资讯类别<select name="kind" defaultValue={initialKind}><option value="summer_camp">夏令营</option><option value="pre_admission">预推免</option></select></label>}
      <label className="biz-field">院校<input name="school" maxLength={250}/></label><label className="biz-field">专业<input name="topic" maxLength={250}/></label>
      <label className="biz-field">开始时间（含）<input type="datetime-local" name="from" max="9999-12-31T23:59" onChange={() => setDateError('')}/></label>
      <label className="biz-field">结束时间（不含）<input type="datetime-local" name="until" max="9999-12-31T23:59" onChange={() => setDateError('')}
        aria-invalid={!!dateError} aria-describedby={dateError ? 'public-date-error' : undefined}/></label>
      <div className="biz-actions"><button className="biz-primary">筛选内容</button><button type="reset" className="button outline">重置筛选</button></div>
      {dateError && <p className="error-panel" id="public-date-error" role="alert">{dateError}</p>}
    </form></Panel>
    <Panel title="已发布内容"><QueryState query={q}>{rows => <>{rows.length ? <div className="biz-cards">{rows.slice(0,pageSize).map(item => <article className="biz-card" key={item.id}><h3><PageLink to={`/public/items/${encodeURIComponent(item.id)}`}>{item.title}</PageLink></h3><Metadata item={item}/><p>{item.preview}</p></article>)}</div>
      : filtered ? <Empty title="没有符合筛选条件的公开内容">请调整筛选条件，或重置筛选查看默认目录。</Empty>
      : <Empty title="暂无公开内容">该目录下尚无可展示的内容，可切换其他目录。</Empty>}
      <PublicationPager rows={rows} idOf={r=>r.id} cursor={cursor} onChange={setCursor}/></>}</QueryState></Panel><GuestLinks/></div>;
}
export function PublicItem({id}: {id:string}) {
  const api = usePublicApi(); const params={path:{id}};
  const q = useQuery({queryKey:['portal','public','item',id],staleTime:0,gcTime:0,queryFn:async({signal})=>dataOrThrow(await api.GET('/public/opportunities/{id}/preview',{params,signal,cache:'no-store'}))});
  return <div className="biz-page"><PageTitle title="公开内容预览" eyebrow="研明通 / 公共目录"/><CatalogueNav/>
    <QueryState query={q}>{item => <>
      <Panel title={item.title}><article className="public-excerpt"><Metadata item={item}/><h3>出版摘录</h3><p style={{whiteSpace:'pre-wrap'}}>{item.preview}</p>
    {(item.kind === 'lecture' || item.kind === 'material') && <><p className="biz-note">仅当本版另获全文公开许可时可阅读或下载。</p><Reader key={`${id}:${item.revision}`} publicOnly readLabel="查看公开全文" downloadLabel="下载公开附件"
      read={async signal=>dataOrThrow(await api.GET('/public/library/{id}/content',{params,signal,cache:'no-store'}))}
      attachment={async signal=>dataOrThrow(await api.GET('/public/library/{id}/attachment',{params,signal,cache:'no-store'}))}/></>}
    </article></Panel>
    <GuestLinks resourceId={id}/>
    </>}</QueryState>
  </div>;
}
