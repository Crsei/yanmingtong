import type { Session } from '@yanmingtong/api-client';

// Build flags never grant an identity. Only a verified system preview can open a restricted build.
export const workspacePreview = import.meta.env.DEV || import.meta.env.MODE === 'workspace-preview';
export function workspaceAvailable(session: Session) {
  return workspacePreview || session.systemPreview === true;
}
