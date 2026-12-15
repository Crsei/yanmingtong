import { lazy, Suspense, type ComponentType } from 'react';
import { useParams } from '@tanstack/react-router';
import { useWorkspace } from '../../lib/workspace';
import { PublicData } from '../../lib/public-api';
import { PageLink } from '../../ui/Business';
import { Loading } from '../../ui/Feedback';
import { isSalesId } from '../sales/model';
import type { Area, PortalPage } from './catalog';
import { workspacePreview } from './availability';
import './business.css';

type Screen = ComponentType<{screen: string; id?: string}>;
const domains: Record<Area,Screen> | undefined = workspacePreview ? {
  contracts: lazy(() => import('../contracts')), blogger: lazy(() => import('../blogger')), academic: lazy(() => import('../academic')),
  teaching: lazy(() => import('../teaching')), payroll: lazy(() => import('../payroll')), cases: lazy(() => import('../cases')),
  finance: lazy(() => import('../finance')), dossier: lazy(() => import('../dossier')), learner: lazy(() => import('../learner')), publishing: lazy(() => import('../publishing')),
} : undefined;
function Denied({ closed = false }: {closed?: boolean}) {
  return <section className="panel"><h1>{closed ? '当前环境未开放此工作区' : '当前身份无法访问此页面'}</h1><PageLink to="/home">返回我的工作台</PageLink></section>;
}
function Content({page}: {page: PortalPage}) {
  const { id } = useParams({strict: false}) as {id?: string};
  const View = domains?.[page.area];
  if (!View) return <Denied closed />;
  if (page.path.includes('$id') && !isSalesId(id)) return <section className="panel"><h1>无效的资源链接</h1><PageLink to={page.anonymous ? '/public/admissions' : '/home'}>返回可用入口</PageLink></section>;
  return <Suspense fallback={<Loading>正在打开业务页面…</Loading>}><View key={`${page.path}:${id ?? ''}`} screen={page.screen} id={id} /></Suspense>;
}
export function PrivateScreen({page}: {page: PortalPage}) {
  const { session } = useWorkspace();
  if (!domains || !page.roles.includes(session.role)) return <Denied closed={!domains} />;
  return <Content page={page} />;
}
export function PublicScreen({page}: {page: PortalPage}) {
  return <div className="workspace public-catalogue">
    <a className="skip-link" href="#workspace-main">跳到主要内容</a>
    <header className="workspace-bar"><span className="workspace-brand"><img src="/brand/symbol.png" width="32" height="24" alt=""/>研明通 · 公开目录</span><a className="public-login" href="/login">登录工作台</a></header>
    <main id="workspace-main" className="workspace-main" tabIndex={-1}>{domains ? <PublicData><Content page={page}/></PublicData> : <Denied closed/>}</main>
  </div>;
}
