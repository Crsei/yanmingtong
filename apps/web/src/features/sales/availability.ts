import { workspacePreview } from '../portal/availability';

// Build-time distribution gate, not authorization. Go enforces the active
// department, salesperson and object ownership on every read and write.
export const salesPreview = workspacePreview || import.meta.env.MODE === 'sales-preview';
