import { createContext, useContext, useEffect, useState, type ReactNode } from 'react';
import { QueryClient, QueryClientProvider } from '@tanstack/react-query';
import { watchInbox, type ApiClient, type Session } from '@yanmingtong/api-client';
import { refreshSession, scopedApi } from './session';

type Workspace = { session: Session; api: ApiClient };
const Scope = createContext<Workspace | null>(null);
export function useWorkspace() {
  const scope = useContext(Scope);
  if (!scope) throw new Error('私有视图需要有效的工作台身份');
  return scope;
}

// Mounted with a fresh React key for every rotated session. Old async reads
// therefore cannot populate a replacement identity's cache, even on the same URL.
export function WorkspaceProvider({ session, children, watchNotifications = true }: { session: Session; children: ReactNode; watchNotifications?: boolean }) {
  const [api] = useState(() => scopedApi(session));
  const [queries] = useState(() => {
    const client = new QueryClient({ defaultOptions: {
      queries: { retry: false, staleTime: 15_000, refetchOnWindowFocus: false }, mutations: { retry: false },
    } });
    // Policy, assignments and grants can change without a new login. Re-entering a business view reads its current projection.
    client.setQueryDefaults(['portal'], { staleTime: 0, gcTime: 0, refetchOnMount: 'always', refetchOnWindowFocus: 'always' });
    return client;
  });
  useEffect(() => {
    if (!watchNotifications) return;
    const events = watchInbox(() => { void queries.invalidateQueries({ queryKey: ['inbox'] }); });
    // A rejected stream (e.g. an expired cookie) can close without a final event.
    events.onerror = () => { if (events.readyState === EventSource.CLOSED) void refreshSession(); };
    return () => events.close();
  }, [queries, watchNotifications]);
  useEffect(() => () => {
    void queries.cancelQueries();
    queries.clear();
  }, [queries]);
  return <Scope.Provider value={{ api, session }}><QueryClientProvider client={queries}>{children}</QueryClientProvider></Scope.Provider>;
}
