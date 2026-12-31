export type AdminSection = 'people' | 'units' | 'rules' | 'audit';

export function createAdmin(options: {
  root: HTMLElement;
  ruleDepartment?: {current:string};
  actor?: { userId: string; displayName: string; departmentAdmin?: boolean };
  request: (route: `admin/${string}`, body?: string) => Promise<Response>;
}): (section: AdminSection | null) => void;

export function node<Tag extends keyof HTMLElementTagNameMap>(tag: Tag, text?: string | number, className?: string): HTMLElementTagNameMap[Tag];
export function button(label: string, action: (event: MouseEvent) => void): HTMLButtonElement;
export function table(labels: string[], rows: (Node | string | number | null | undefined)[][]): HTMLDivElement;
