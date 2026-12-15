import { queryOptions } from '@tanstack/react-query';
import type { ApiClient } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { salesKeys } from './model';

export const inaccessible = (error: unknown): error is ApiFailure =>
  error instanceof ApiFailure && (error.status === 401 || error.status === 403 || error.status === 404);

export const leadRead = (api: ApiClient, id: string) => queryOptions({
  queryKey: salesKeys.detail(id), staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads/{id}', { params: { path: { id } }, signal })),
});

export const followRead = (api: ApiClient, id: string, cursor?: string) => queryOptions({
  queryKey: [...salesKeys.history(id), 'recent', cursor ?? null], staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads/{id}/follow-ups', {
    params: { path: { id }, query: { order: 'recent', limit: 20, cursor } }, signal,
  })),
});

export const candidateRead = (api: ApiClient, id: string, cursor?: string) => queryOptions({
  queryKey: ['sales', 'candidates', id, cursor ?? null], staleTime: 0,
  queryFn: async ({ signal }) => dataOrThrow(await api.GET('/sales/leads/{id}/candidates', {
    params: { path: { id }, query: { limit: 20, cursor } }, signal,
  })),
});
