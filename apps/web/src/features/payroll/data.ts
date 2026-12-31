import { useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { ApiClient, components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';

export type Claim = components['schemas']['B4Claim'];
export type Source = components['schemas']['B4Source'];
export type Settlement = components['schemas']['B4Settlement'];
export type FileView = components['schemas']['FileView'];
export type PaymentInput = components['schemas']['B4PaymentInput'];
export type Payment = components['schemas']['B4Payment'];
export type ClaimKind = components['schemas']['B4ClaimInput']['kind'];
export const moneyPattern = '[0-9]{1,18}(\\.[0-9]{1,4})?';
export const unitsPattern = '[0-9]{1,12}(\\.[0-9]{1,8})?';
const kinds: Record<ClaimKind | 'expense', string> = { lesson: '授课课时', project: '单个项目', labor: '其他劳务', extra: '额外工作', fixed: '固定月薪', frontend: '前端费用', patent: '专利代理', expense: '其他支出', correction: '冲补差' };
export const kindName = (value: string) => Object.hasOwn(kinds, value) ? kinds[value as keyof typeof kinds] : value;
export const draftable = (value: string): value is ClaimKind => value !== 'expense' && Object.hasOwn(kinds, value);
const categories = {
  portfolio: '作品集', design_software: '设计软件课', gpa: '绩点课', paper: '论文', patent: '专利', competition: '竞赛', other: '其他',
  sales: '销售', blogger: '博主', consulting: '咨询', channel: '渠道', intermediary: '中介', operations: '运营', personnel: '人员',
  department_public: '部门公共支出', department_construction: '部门建设支出',
};
export const categoryName = (v: string) => v.startsWith('delivery:') ? v.slice(9) : Object.hasOwn(categories, v) ? categories[v as keyof typeof categories] : v;
export const claimCategory = (row: Claim | Source) => row.lesson?.entryCategory ?? categoryName(row.category);
export const states: Record<string, string> = { draft: '待提交', pending: '待财务审核', rejected: '已驳回', verified: '已核验', settling: '待结算', settled: '已结算' };
export const stateName = (v: string) => Object.hasOwn(states, v) ? states[v] : v;
export const directionName = (v: Claim['direction']) => v === 'in' ? '退回' : '支出';
export const claimPath = (teacher: boolean, id: string) => `${teacher ? '/teaching/settlements' : '/finance/reviews'}/${encodeURIComponent(id)}`;
export const settlementPath = (id: string) => `/finance/settlements/${encodeURIComponent(id)}`;
const size = 25;
function slicePage<T extends {id: string}>(items: T[]) {
  if (items.length <= size) return { items, next: undefined };
  return { items: items.slice(0, size), next: items[size - 1]!.id };
}
async function readClaims(api: ApiClient, teacher: boolean, query: {limit: number; cursor?: string; month?: string}, signal: AbortSignal) {
  const path = teacher ? '/teaching/me/statements' : '/finance/claims';
  return dataOrThrow(await api.GET(path, { params: { query }, signal })).items;
}
export function useClaims(teacher: boolean, cursor?: string, month?: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'payroll', 'claims', teacher, month, cursor], queryFn: async ({ signal }) => slicePage(await readClaims(api, teacher, { limit: size + 1, cursor, month: month || undefined }, signal)) });
}
export function useSources(teacher: boolean, cursor?: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'payroll', 'sources', teacher, cursor], queryFn: async ({ signal }) => slicePage(dataOrThrow(await api.GET(teacher ? '/teaching/me/claim-sources' : '/finance/claim-sources', { params: { query: { limit: size + 1, cursor } }, signal })).items) });
}
export function useClaim(teacher: boolean, id: string) {
  const { api } = useWorkspace();
  // No by-ID claim grant. Seek only within this role's authorized UUID-ordered
  // collection. Do not cache detail across a session or fall back to finance.
  return useQuery({ queryKey: ['portal', 'payroll', 'claim', teacher, id], staleTime: 0, queryFn: async ({ signal }) => {
    let cursor: string | undefined;
    const target = id.toLowerCase();
    while (true) {
      const rows = await readClaims(api, teacher, { limit: 100, cursor }, signal);
      const row = rows.find(r => r.id === target);
      if (row) return row;
      const last = rows.at(-1)?.id;
      if (rows.length < 100 || !last || last >= target) return null;
      cursor = last;
    }
  } });
}
export function useSettlement(id: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: ['portal', 'payroll', 'settlement', id], staleTime: 0, queryFn: async ({signal}) => dataOrThrow(await api.GET('/finance/settlements/{id}', { params: { path: { id } }, signal })) });
}

// All non-idempotent writes wait for explicit reconciliation after an unknown
// result; a failed response never increments a version locally.
export interface PostingStatus {
  busy: boolean;
  uncertain: boolean;
  error: string;
  reconcile: () => Promise<boolean>;
}
export function usePosting() {
  const cache = useQueryClient();
  const gate = useRef(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [uncertain, setUncertain] = useState(false);
  async function post<T>(request: () => Promise<T>, accepted: (value: T) => void) {
    if (gate.current || uncertain) return;
    gate.current = true; setBusy(true); setError('');
    try {
      const result = await request();
      accepted(result);
      await cache.invalidateQueries({ queryKey: ['portal'] });
    } catch (e) {
      const unknown = !(e instanceof ApiFailure) || e.status >= 500;
      setError(unknown ? '结果未确认，请先重新读取业务记录，不要另建或重复提交。' : explain(e));
      setUncertain(unknown || (e instanceof ApiFailure && e.problem.code === 'finance_state_conflict'));
      if (!unknown && e instanceof ApiFailure && (e.status === 403 || e.status === 404 || e.status === 409)) await cache.invalidateQueries({ queryKey: ['portal'] });
    } finally { gate.current = false; setBusy(false); }
  }
  async function reconcile() {
    if (gate.current) return false;
    gate.current = true; setBusy(true);
    try {
      await cache.refetchQueries({ queryKey: ['portal', 'payroll'], type: 'active' }, { throwOnError: true });
      setUncertain(false); setError(''); return true;
    } catch (e) { setError(explain(e)); return false; }
    finally { gate.current = false; setBusy(false); }
  }
  return { post, reconcile, error, busy, uncertain };
}
