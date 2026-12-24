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

// Public catalogue pages normally make no identity request. This flag only
// tells them to recheck /me for a return bar; it cannot authorize a route.
const previewHint = 'ymt:system-preview';
export function hasSystemPreviewHint() {
  try { return sessionStorage.getItem(previewHint) === '1'; }
  catch { return false; }
}

function publish(next: Snapshot) {
  window.clearTimeout(expires);
  snapshot = next;
  if (next.state === 'active' || next.state === 'anonymous') {
    try {
      if (next.state === 'active' && next.session.systemPreview) sessionStorage.setItem(previewHint, '1');
      else sessionStorage.removeItem(previewHint);
    } catch { /* Private business routes work without browser storage. */ }
  }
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
    else {
      const session = dataOrThrow(result);
      // Hidden tabs can miss the broadcast. Never restore an old detail URL
      // under another binding when focus or connectivity returns.
      if ((snapshot.state === 'active' || snapshot.state === 'verifying') &&
          snapshot.session.userId === session.userId && snapshot.session.bindingId !== session.bindingId &&
          !snapshot.session.previewAdminBindingId && !session.previewAdminBindingId) {
        openWorkHome();
        return;
      }
      publish({ state: 'active', session });
    }
  } catch (error) {
    if (request === checking) publish({ state: 'unavailable', error });
  } finally {
    if (request === checking) checking = undefined;
  }
}

function signalTabs(event = 'changed') {
  if (channel) { channel.postMessage(event); return; }
  try {
    localStorage.setItem(channelName, event);
    localStorage.removeItem(channelName);
  } catch { /* Focus/pageshow will revalidate if browser storage is unavailable. */ }
}

// Never mount a replacement identity on an old student/contract URL. A fresh
// document also disposes in-flight requests, open dialogs and the inbox stream.
function openWorkHome() {
  cancelCheck();
  publish({ state: 'checking' });
  window.location.replace('/home');
}

function tabChanged(event: unknown) {
  if (event === 'work-changed') openWorkHome();
  else void refreshSession('replace');
}

export async function switchWorkIdentity(bindingId: string) {
  if (snapshot.state !== 'active' || !snapshot.session.canSwitchIdentity) throw new Error('请重新核对当前工作身份。');
  const original = snapshot.session;
  try {
    const response = await identityApi.POST('/sessions/switch', { body: { bindingId } });
    if (response.error) throw new ApiFailure(response.response.status, response.error);
    if (response.response.status !== 204) throw new Error('未能确认切换结果。');
  } catch (error) {
    // A lost response can follow a committed rotation. Reconcile the cookie
    // before allowing a second submission, never retry the mutation.
    if (error instanceof ApiFailure && error.status < 500 && error.status !== 401 && error.problem.code !== 'csrf_failed') throw error;
    await refreshSession('resume');
    const current = getSnapshot();
    if (current.state !== 'active' || current.session.csrfToken === original.csrfToken) throw error;
  }
  signalTabs('work-changed');
  openWorkHome();
}

let started = false;
export function startSession() {
  if (started) return;
  started = true;
  if (typeof BroadcastChannel !== 'undefined') {
    channel = new BroadcastChannel(channelName);
    channel.onmessage = e => tabChanged(e.data);
  } else {
    window.addEventListener('storage', e => { if (e.key === channelName && e.newValue) tabChanged(e.newValue); });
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
async function confirmPreview(result: { response: Response; error?: components['schemas']['ApiError'] }) {
  if (!result.response.ok) {
    if (result.response.status === 401 || result.error?.code === 'csrf_failed') await refreshSession('replace');
    if (result.error) throw new ApiFailure(result.response.status, result.error);
    throw new Error('切换预览失败');
  }
  signalTabs();
  await refreshSession('replace');
  if (snapshot.state !== 'active') throw new Error('无法确认预览身份');
  return snapshot.session;
}

export async function switchPreview(bindingId: string) {
  const view = await confirmPreview(await identityApi.POST('/sessions/preview', { body: { bindingId } }));
  if (view.bindingId !== bindingId || !view.previewAdminBindingId || view.systemPreview) throw new Error('无法确认本机预览身份');
}

export async function enterSystemPreview(target: components['schemas']['SystemPreviewInput']) {
  if (snapshot.state !== 'active') throw new Error('请重新确认登录身份');
  const original = snapshot.session;
  const owner = original.previewAdminBindingId ?? original.bindingId;
  const view = await confirmPreview(await identityApi.POST('/system/workspace', { body: target }));
  if (!view.systemPreview || !!view.departmentPreview !== !!(original.departmentAdmin || original.departmentPreview) ||
    view.previewAdminBindingId !== owner || view.csrfToken === original.csrfToken ||
    view.departmentId !== target.departmentId || view.role !== target.role ||
    view.previewStudentId !== target.studentId || view.roleOnly !== (!target.bindingId && !target.studentId) ||
    (target.bindingId && target.bindingId !== view.bindingId)) {
    throw new Error('无法确认所选部门和岗位');
  }
}

export async function leaveSystemPreview() {
  if (snapshot.state !== 'active' || !snapshot.session.systemPreview) throw new Error('当前不在全局预览中');
  const original = snapshot.session;
  const view = await confirmPreview(await identityApi.DELETE('/system/workspace'));
  if (!(original.departmentPreview ? view.departmentAdmin : view.systemAdmin) || view.bindingId !== original.previewAdminBindingId || view.csrfToken === original.csrfToken) {
    throw new Error('无法确认原管理身份');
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
  api.use({
    onRequest({ request }) {
      // Same-browser tabs share the cookie. A stale tab must not receive a
      // different department's projection before the rotation signal arrives.
      if (request.method === 'GET' && !session.previewAdminBindingId) request.headers.set('X-Work-Identity', session.bindingId);
      if (session.systemPreview && request.method !== 'GET') {
        throw new ApiFailure(403, { code: 'preview_read_only', message: '正在只读预览，未提交任何变更。请使用岗位本人账号办理。', requestId: '' });
      }
    },
    onResponse({ response }) {
      if (snapshot.state === 'active' && snapshot.session.csrfToken === session.csrfToken) {
        if (response.status === 401) void refreshSession('replace');
        else if (response.status === 409 && response.headers.has('X-Work-Identity-Changed')) openWorkHome();
      }
    },
  });
  return api;
}
