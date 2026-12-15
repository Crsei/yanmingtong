import { useEffect, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { ApiClient, components, Session } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, PageTitle } from '../../ui/Business';
import { Empty, Failure, Loading } from '../../ui/Feedback';
import { Admissions } from './Admissions';
import { Directory } from './Directory';
import { DirectorOverview } from './DirectorOverview';
import { Contracts, Finance, Learning, Profile, Programs, Services } from './Records';
import './dossier.css';

type StudentProfile = components['schemas']['B5PProfile'];
const labels = { overview: '档案总览', profile: '基础资料', contracts: '合同与服务', services: '履约服务', learning: '学习过程', finance: '财务情况', admissions: '升学记录' };
type Zone = keyof typeof labels;
type DetailZone = Exclude<Zone, 'profile'>;
const roles: Partial<Record<Session['role'], readonly Zone[]>> = {
  sales: ['profile', 'contracts'], director: ['overview', 'profile', 'contracts', 'admissions'],
  academic: ['profile', 'services', 'learning', 'admissions'], advisor: ['profile', 'learning', 'admissions'], finance: ['profile', 'finance'],
};
const fresh = { staleTime: 0, gcTime: 0, refetchOnWindowFocus: true, retry: false } as const;

function ReadFailure({ error, retry }: { error: unknown; retry: () => void }) {
  return <>{error instanceof ApiFailure && (error.status === 403 || error.status === 404) && <p className="biz-note" role="status">此记录不存在或当前身份已无法查阅。不会显示之前读取的内容。</p>}<Failure error={error} retry={retry} /></>;
}

async function fetchZone(api: ApiClient, id: string, zone: DetailZone, signal: AbortSignal) {
  const options = { params: { path: { id } }, signal };
  switch (zone) {
    case 'overview': return { zone, data: dataOrThrow(await api.GET('/students/{id}/overview', options)) } as const;
    case 'contracts': return { zone, data: dataOrThrow(await api.GET('/students/{id}/contracts', options)) } as const;
    case 'services': return { zone, data: dataOrThrow(await api.GET('/students/{id}/services', options)) } as const;
    case 'learning': return { zone, data: dataOrThrow(await api.GET('/students/{id}/learning', options)) } as const;
    case 'finance': return { zone, data: dataOrThrow(await api.GET('/students/{id}/finance', options)) } as const;
    case 'admissions': return { zone, data: dataOrThrow(await api.GET('/students/{id}/admissions', options)) } as const;
  }
}
function ZonePanel({ id, zone, profile, onDenied }: { id: string; zone: DetailZone; profile: StudentProfile; onDenied: (e: ApiFailure) => void }) {
  const { api, session } = useWorkspace();
  const query = useQuery({ ...fresh, queryKey: ['portal', 'dossier', session.bindingId, id, zone], queryFn: ({ signal }) => fetchZone(api, id, zone, signal) });
  useEffect(() => {
    if (query.isError && query.error instanceof ApiFailure && (query.error.status === 403 || query.error.status === 404)) onDenied(query.error);
  }, [query.isError, query.error, onDenied]);
  if (query.isError) return <ReadFailure error={query.error} retry={() => void query.refetch()} />;
  if (query.isPending || !query.isFetchedAfterMount) return <Loading>正在读取{labels[zone]}…</Loading>;
  const record = query.data;
  switch (record.zone) {
    case 'overview': return <DirectorOverview data={record.data} programs={profile.programs} />;
    case 'contracts': return <Contracts id={id} data={record.data} />;
    case 'services': return <Services id={id} data={record.data} />;
    case 'learning': return <Learning id={id} data={record.data} />;
    case 'finance': return <Finance id={id} data={record.data} />;
    case 'admissions': return <Admissions id={id} student={profile.name} data={record.data} grants={profile.admissionActions ?? []} refresh={async () => (await query.refetch()).isSuccess} onDenied={onDenied} />;
  }
}
function Dossier({ id, allowed }: { id: string; allowed: readonly Zone[] }) {
  const { api, session } = useWorkspace();
  const initial = allowed[0] ?? 'profile';
  const [selected, setSelected] = useState<Zone>(initial);
  const [denial, setDenial] = useState<ApiFailure>();
  const queries = useQueryClient();
  const profile = useQuery({ ...fresh, queryKey: ['portal', 'dossier', session.bindingId, id, 'profile'],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/students/{id}/profile', { params: { path: { id } }, signal })) });
  // Staff scope is established by profile before any section is mounted. A
  // director's admissions read additionally needs a live, student-specific grant.
  const zones = allowed.filter(z => z !== 'admissions' || session.role !== 'director' || !!profile.data?.admissionActions?.length);
  const active = zones.includes(selected) ? selected : 'profile';
  async function openZone(z: Zone) {
    if (z === 'admissions' && session.role === 'director') {
      const checked = await profile.refetch();
      if (!checked.isSuccess || !checked.data.admissionActions?.length) return;
    }
    setSelected(z);
  }
  return <div className="biz-page dossier"><div className="page-heading"><PageTitle title="学生 360 档案">{session.role === 'director' ? '核对本部门学生的学习进度、服务记录和收支汇总。' : '仅展示当前职务可读的分区。'}</PageTitle><PageLink className="text-action" to="/students">返回学生档案目录</PageLink></div>
    {denial ? <ReadFailure error={denial} retry={async () => { await profile.refetch(); setSelected(initial); setDenial(undefined); }} />
      : profile.isError ? <ReadFailure error={profile.error} retry={() => void profile.refetch()} />
      : profile.isPending || !profile.isFetchedAfterMount ? <Loading>正在核对学生档案权限…</Loading>
      : <><Profile data={profile.data} actions={<>
        <nav aria-label="档案分区" className="biz-tabs">{zones.map(z => <button key={z} type="button" disabled={profile.isFetching} aria-pressed={active === z} onClick={() => void openZone(z)}>{labels[z]}</button>)}</nav>
        <button type="button" className="button outline" disabled={profile.isFetching} onClick={async () => {
          const checked = await profile.refetch();
          if (checked.isSuccess && active !== 'profile' && (active !== 'admissions' || session.role !== 'director' || checked.data.admissionActions?.length)) {
            await queries.refetchQueries({ queryKey: ['portal', 'dossier', session.bindingId, id, active], type: 'active', exact: true });
          }
        }}>刷新档案</button></>} />
        {active === 'profile' ? <Programs data={profile.data} /> : <ZonePanel key={active} id={id} zone={active} profile={profile.data} onDenied={setDenial} />}
      </>}
  </div>;
}
export default function Screen({ screen, id }: { screen: string; id?: string }) {
  const { session } = useWorkspace();
  const allowed = roles[session.role];
  if (!allowed) return <Empty title="当前身份不能访问学生 360 档案">请返回当前身份的工作台。</Empty>;
  if (screen === 'directory') return <Directory key={session.bindingId} />;
  if (screen === 'dossier' && id) return <Dossier key={`${session.bindingId}:${id}`} id={id} allowed={allowed} />;
  return <Empty title="未找到学生档案页面">请从学生档案目录选择记录。</Empty>;
}
