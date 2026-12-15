import type { ApiClient, components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';

type S = components['schemas'];
export type Kind = 'competition' | 'patent';
export type Staff = 'academic' | 'teacher';
export type Competition = S['B3Competition'];
export type Patent = S['B3Patent'];
export type Delivery = S['B3Delivery'];
export type CaseView = { delivery: Delivery; record?: Competition | Patent };
export const names = { competition: '竞赛', patent: '专利' };
export const routes = { competition: '/competitions', patent: '/patents' };
export const patentTypes = { software: '软著', design: '外观', utility: '实用新型', invention: '发明' };
export const goals = { application: '申请', grant: '授权' };
export const paths = { personal: '个人', school: '学校' };
export const statuses = { fee_reduced: '已办理费减', school_complete: '学校流程已完成', accepted: '已受理', published: '已公开', granted: '已授权' };

export function artifact(value: string) {
  try {
    const url = new URL(value);
    return /^https?:\/\//.test(value) && !url.username && !url.password ? url.href : undefined;
  } catch { return undefined; }
}

export type Row = { delivery: Delivery; studentName?: string; teacherName?: string; pending: boolean };
export async function listCases(api: ApiClient, role: Staff, kind: Kind, signal: AbortSignal) {
  if (role === 'academic') {
    const overview = dataOrThrow(await api.GET('/academic/overview', { signal }));
    return overview.items.filter(item => item.delivery.kind === kind).map(({ delivery, studentName, teacherName, alert }): Row => ({
      delivery: { ...delivery, alert }, studentName, teacherName, pending: !delivery.completed,
    }));
  }
  const overview = dataOrThrow(await api.GET('/teaching/me/overview', { signal }));
  const pending = new Set(overview.pending.map(d => d.id));
  return overview.assigned.filter(delivery => delivery.kind === kind).map((delivery): Row => ({
    delivery, studentName: delivery.studentName, pending: pending.has(delivery.id),
  }));
}

export async function readCase(api: ApiClient, role: Staff, kind: Kind, id: string, signal: AbortSignal): Promise<CaseView> {
  const options = { params: { path: { id } }, signal };
  const res = kind === 'competition' ? await api.GET('/competitions/{id}', options) : await api.GET('/patents/{id}', options);
  if (res.response.status !== 404 || res.error?.code !== 'not_found') {
    const record = dataOrThrow<Competition | Patent>(res);
    return { delivery: record.delivery, record };
  }
  // Missing case facts and inaccessible cases deliberately share a 404. Only a
  // second, freshly authorized, matching delivery can start a version-zero case.
  const delivery = role === 'academic' ? dataOrThrow(await api.GET('/academic/deliveries/{id}', options))
    : dataOrThrow(await api.GET('/teaching/tasks/{id}', options)).delivery;
  if (delivery.kind !== kind) throw new ApiFailure(404, res.error);
  return { delivery };
}

export function accessLost(e: unknown): e is ApiFailure {
  return e instanceof ApiFailure && [401, 403, 404].includes(e.status);
}
