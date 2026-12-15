import { createApiClient, type components, type Session } from '@yanmingtong/api-client';
import { useSyncExternalStore } from 'react';
import { ApiFailure, dataOrThrow } from './api';

type Snapshot =
  | { state: 'checking' }
  | { state: 'anonymous'; passwordChanged?: true }
  | { state: 'unavailable'; error: unknown }
  | { state: 'active' | 'verifying'; session: Session };
let snapshot: Snapshot = { state: 'checking' };
const listeners = new Set<() => void>();
const subscribe = (notify: () => void) => { listeners.add(notify); return () => { listeners.delete(notify); }; };
const getSnapshot = () => snapshot;
export function useSession() { return useSyncExternalStore(subscribe, getSnapshot); }

let checking: AbortController | undefined;
let expires: number | undefined;
const channelName = 'yanmingtong:session-changed';
let channel: BroadcastChannel | undefined;

function publish(next: Snapshot) {
  window.clearTimeout(expires);
  snapshot = next;
  if (next.state === 'active') {
    const ms = Date.parse(next.session.expiresAt) - Date.now();
    expires = window.setTimeout(() => void refreshSession('replace'), Math.min(2_147_483_647, Math.max(1_000, ms)));
  }
  for (const notify of listeners) notify();
}
const identityApi = createApiClient(() => snapshot.state === 'active' ? snapshot.session : undefined);

function cancelCheck() { checking?.abort(); checking = undefined; }

// A tab signal never carries identity or credentials. Hide the old scope first,
// then authenticate the cookie again. A late /me must not undo a login/logout.
export async function refreshSession(mode: 'background' | 'replace' | 'resume' = 'background') {
  if (checking && mode === 'background') return;
  cancelCheck();
  const request = new AbortController();
  checking = request;
  if (mode === 'replace' && snapshot.state !== 'checking') publish({ state: 'checking' });
  // On tab return keep an unsent draft in memory, but hide the entire scope
  // (including dialogs) until /me verifies it. Rotation/401 destroys the scope.
  if (mode === 'resume' && snapshot.state === 'active') publish({ state: 'verifying', session: snapshot.session });
  try {
    const result = await identityApi.GET('/me', { signal: request.signal, cache: 'no-store' });
    if (request !== checking) return;
    if (result.response.status === 401) publish({ state: 'anonymous' });
    else publish({ state: 'active', session: dataOrThrow(result) });
  } catch (error) {
    if (request === checking) publish({ state: 'unavailable', error });
  } finally {
    if (request === checking) checking = undefined;
  }
}

function signalTabs() {
  if (channel) { channel.postMessage('changed'); return; }
  try {
    localStorage.setItem(channelName, 'changed');
    localStorage.removeItem(channelName);
  } catch { /* Focus/pageshow will revalidate if browser storage is unavailable. */ }
}

let started = false;
export function startSession() {
  if (started) return;
  started = true;
  if (typeof BroadcastChannel !== 'undefined') {
    channel = new BroadcastChannel(channelName);
    channel.onmessage = () => void refreshSession('replace');
  } else {
    window.addEventListener('storage', e => { if (e.key === channelName && e.newValue) void refreshSession('replace'); });
  }
  window.addEventListener('pagehide', e => { if (e.persisted) { cancelCheck(); publish({ state: 'checking' }); } });
  window.addEventListener('pageshow', e => { if (e.persisted) void refreshSession('replace'); });
  document.addEventListener('visibilitychange', () => {
    if (!document.hidden) void refreshSession('resume');
  });
  window.addEventListener('online', () => void refreshSession());
  void refreshSession();
}

export async function login(input: components['schemas']['LoginInput']) {
  const issued = dataOrThrow(await identityApi.POST('/sessions', { body: input }));
  signalTabs();
  // A credential POST can succeed even when the browser rejects the cookie.
  // Do not reveal any private view until /me confirms this session.
  await refreshSession('replace');
  if (snapshot.state !== 'active' || snapshot.session.csrfToken !== issued.csrfToken) {
    throw new Error('未能确认本次登录的会话');
  }
}

// No credentials or role names cross tabs. Only the cookie confirmed by /me
// can activate the new scope; rotation tears down the previous query cache.
export async function switchPreview(bindingId: string) {
  const result = await identityApi.POST('/sessions/preview', { body: { bindingId } });
  if (!result.response.ok) {
    if (result.response.status === 401) await refreshSession('replace');
    if (result.error) throw new ApiFailure(result.response.status, result.error);
    throw new Error('切换预览失败');
  }
  signalTabs();
  await refreshSession('replace');
  if (snapshot.state !== 'active' || snapshot.session.bindingId !== bindingId || !snapshot.session.previewAdminBindingId) {
    throw new Error('无法确认预览身份');
  }
}

export async function changePassword(oldPassword: string, newPassword: string) {
  const result = await identityApi.POST('/me/password', { body: { oldPassword, newPassword } });
  if (!result.response.ok) {
    if (result.response.status === 401 || result.error?.code === 'csrf_failed') await refreshSession('replace');
    if (result.error) throw new ApiFailure(result.response.status, result.error);
    throw new Error('修改密码失败');
  }
  cancelCheck();
  publish({ state: 'anonymous', passwordChanged: true });
  signalTabs();
}

export async function logout() {
  const result = await identityApi.DELETE('/sessions/current');
  // A revoked/expired cookie is already logged out. Do not pretend a failed
  // request invalidated the cookie: keep the screen and offer a real retry.
  if (result.response.status !== 401 && !result.response.ok) {
    if (result.error) throw new ApiFailure(result.response.status, result.error);
    throw new Error('退出失败');
  }
  cancelCheck();
  publish({ state: 'anonymous' });
  signalTabs();
}

export function scopedApi(session: Session) {
  const api = createApiClient(() => session);
  api.use({ onResponse({ response }) {
    if (response.status === 401 && snapshot.state === 'active' && snapshot.session.csrfToken === session.csrfToken) {
      void refreshSession('replace');
    }
  } });
  return api;
}
