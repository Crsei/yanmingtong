import type { components } from '@yanmingtong/api-client';
import { createContext, useContext, type RefObject } from 'react';

export type Lead = components['schemas']['Lead'];
export type LeadStatus = Lead['status'];
export type OpenStatus = components['schemas']['OpenStatus'];
export type LeadOrigin = Lead['origin'];
export type SalesSearch = { status?: LeadStatus; origin?: LeadOrigin; cursor?: string };
export const openStatuses = [
  '待接待', '一咨', '试听课进行中', '方案沟通第一轮', '方案沟通第二轮', '方案沟通第三轮',
  '合同修改敲定', '逼单', '暂缓跟进', '放弃签单',
] as const satisfies readonly OpenStatus[];
export const leadStatuses = [...openStatuses, '已签单'] as const satisfies readonly LeadStatus[];

export function isSalesId(value: unknown): value is string {
  return typeof value === 'string' && /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(value);
}
export function parseSalesSearch(raw: Record<string, unknown>): SalesSearch {
  return {
    status: leadStatuses.find(status => status === raw.status),
    origin: raw.origin === 'sales' || raw.origin === 'blogger' ? raw.origin : undefined,
    cursor: isSalesId(raw.cursor) ? raw.cursor : undefined,
  };
}

export const salesKeys = {
  lists: ['sales', 'list'],
  detail: (id: string) => ['sales', 'detail', id] as const,
  history: (id: string) => ['sales', 'history', id] as const,
  offers: ['sales', 'offers'],
} as const;

export type LeadReturn = { id: string; items: Lead[] };
// Inside the authenticated sales layout, not the URL, browser history, or disk.
export const SalesTerms = createContext<{
  term: string;
  setTerm: (value: string) => void;
  lastLeadLink: RefObject<LeadReturn | null>;
} | null>(null);
export function useSalesTerms() {
  const value = useContext(SalesTerms);
  if (!value) throw new Error('客户查询需要有效的销售工作区');
  return value;
}
