import { queryOptions } from '@tanstack/react-query';
import type { ApiClient, components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';

export type Schema = components['schemas'];
export const categories = { intermediary: '中介费', blogger: '博主费', consulting: '咨询费', channel: '渠道费', sales: '销售费', operations: '运营费' };
export const feeRead = (api: ApiClient, id: string, currency: string, cursor?: string) => queryOptions({
  queryKey: ['portal', 'student-fees', id, currency, cursor], staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/students/{id}/fees', {
    params: { path: { id }, query: { currency, cursor, limit: 20 } }, signal,
  })),
});
export const leadRead = (api: ApiClient, id: string) => queryOptions({
  queryKey: ['portal', 'contract-lead', id], staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads/{id}', { params: { path: { id } }, signal })),
});
export const planRead = (api: ApiClient, id: string) => queryOptions({
  queryKey: ['portal', 'contract-plan', id], staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads/{id}/plan', { params: { path: { id } }, signal })),
});
export const contractRead = (api: ApiClient, id: string) => queryOptions({
  queryKey: ['portal', 'student-contracts', id], staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/students/{id}/contracts', { params: { path: { id } }, signal })),
});
