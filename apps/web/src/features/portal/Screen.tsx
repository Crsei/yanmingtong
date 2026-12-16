import { lazy, Suspense, useEffect, type ComponentType } from 'react';
import { useParams } from '@tanstack/react-router';
import type { Session } from '@yanmingtong/api-client';
import { hasSystemPreviewHint, startSession, useSession } from '../../lib/session';
import { useWorkspace } from '../../lib/workspace';
import { PublicData } from '../../lib/public-api';
import { PageLink } from '../../ui/Business';
import { Loading } from '../../ui/Feedback';
import { isSalesId } from '../sales/model';
import SystemPreviewBar from '../system/SystemPreviewBar';
import type { Area, PortalPage } from './catalog';
import { workspaceAvailable, workspacePreview } from './availability';
import './business.css';

type Screen = ComponentType<{screen: string; id?: string}>;
const domains: Record<Area,Screen> = {
  contracts: lazy(() => import('../contracts')), blogger: lazy(() => import('../blogger')), academic: lazy(() => import('../academic')),
  teaching: lazy(() => import('../teaching')), payroll: lazy(() => import('../payroll')), cases: lazy(() => import('../cases')),
  finance: lazy(() => import('../finance')), dossier: lazy(() => import('../dossier')), learner: lazy(() => import('../learner')), publishing: lazy(() => import('../publishing')),
};
function Denied({ closed = false }: {closed?: boolean}) {
  return <section className="panel"><h1>{closed ? '当前环境未开放此工作区' : '当前身份无法访问此页面'}</h1><PageLink to="/home">返回我的工作台</PageLink></section>;
}
function Content({page}: {page: PortalPage}) {
  const { id } = useParams({strict: false}) as {id?: string};
  const View = domains[page.area];
  if (page.path.includes('$id') && !isSalesId(id)) return <section className="panel"><h1>无效的资源链接</h1><PageLink to={page.anonymous ? '/public/admissions' : '/home'}>返回可用入口</PageLink></section>;
  return <Suspense fallback={<Loading>正在打开业务页面…</Loading>}><View key={`${page.path}:${id ?? ''}`} screen={page.screen} id={id} /></Suspense>;
}
export function PrivateScreen({page}: {page: PortalPage}) {
  const { session } = useWorkspace();
  if (!workspaceAvailable(session)) return <Denied closed />;
  if (!page.roles.includes(session.role) || (session.systemPreview && (page.screen === 'dividends' || page.screen === 'dividend'))) return <Denied />;
  return <Content page={page} />;
}
export function PublicScreen({page}: {page: PortalPage}) {
  // Ordinary public documents never start identity checks. A hint permits /me, not access.
  return hasSystemPreviewHint() ? <PreviewCatalogue page={page} /> : <Catalogue page={page} />;
}
function PreviewCatalogue({page}: {page: PortalPage}) {
  useEffect(startSession, []);
  const auth = useSession();
  if (!workspacePreview && (auth.state === 'checking' || auth.state === 'verifying')) return <Loading>正在核对预览身份…</Loading>;
  const preview = auth.state === 'active' && auth.session.systemPreview === true ? auth.session : undefined;
  return <Catalogue page={page} preview={preview} />;
}
function Catalogue({page, preview}: {page: PortalPage; preview?: Session}) {
  return <div className="workspace public-catalogue">
    <a className="skip-link" href="#workspace-main">跳到主要内容</a>
    {preview && <SystemPreviewBar session={preview} />}
    <header className="workspace-bar"><span className="workspace-brand"><img src="/brand/symbol.png" width="32" height="24" alt=""/>研明通 · 公开目录</span>{!preview && <a className="public-login" href="/login">登录工作台</a>}</header>
    <main id="workspace-main" className="workspace-main" tabIndex={-1}>{workspacePreview || preview ? <PublicData><Content page={page}/></PublicData> : <Denied closed/>}</main>
  </div>;
}
