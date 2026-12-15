import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { createApiClient } from '@yanmingtong/api-client';
import { useState, type ReactNode } from 'react';

// An anonymous page never uses the signed-in cookie, even when a user opens its link in the same tab.
const client = createApiClient(() => undefined);
const cataloguePath = /^\/api\/v1\/public\/(opportunities(?:\/[a-f\d-]+\/preview)?|library\/[a-f\d-]+\/(?:content|attachment))$/i;
client.use({ onRequest({request}) {
  if (request.method !== 'GET' || !cataloguePath.test(new URL(request.url).pathname)) throw new Error('非公开目录请求');
  return new Request(request, {credentials: 'omit', cache: 'no-store', redirect: 'error'});
} });
export function usePublicApi(): Pick<typeof client,'GET'> { return client; }
export function PublicData({children}: {children: ReactNode}) {
  const [queries] = useState(() => new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 0, gcTime: 0 } } }));
  return <QueryClientProvider client={queries}>{children}</QueryClientProvider>;
}
