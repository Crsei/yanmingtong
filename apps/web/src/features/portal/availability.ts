import type { Session } from '@yanmingtong/api-client';

// Anonymous pages, local HTTP uploads and the demo console remain preview-only.
export const workspacePreview = import.meta.env.DEV || import.meta.env.MODE === 'workspace-preview';
export const salesPreview = import.meta.env.MODE === 'sales-preview';

export function workspaceAvailable(session: Session) {
  if (workspacePreview || session.systemPreview) return true;
  return import.meta.env.MODE === 'production' && session.role !== 'guest' && !session.previewAdminBindingId;
}
