// An isolated distribution, not an entitlement. Every business API still checks its active binding.
export const workspacePreview = import.meta.env.DEV || import.meta.env.MODE === 'workspace-preview';
