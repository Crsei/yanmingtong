import type { ReactNode } from 'react';
import { explain } from '../lib/api';

export function Loading({ children = '正在加载…' }: { children?: ReactNode }) {
  return <p role="status" className="state-line"><span className="state-dot" aria-hidden="true" />{children}</p>;
}

export function Failure({ error, retry }: { error: unknown; retry?: () => void }) {
  return <div className="error-panel" role="alert">
    <p>{explain(error)}</p>
    {retry && <button className="button outline" type="button" onClick={retry}>重新加载</button>}
  </div>;
}

export function Empty({ title, children }: { title: string; children: ReactNode }) {
  return <div className="empty-state"><strong>{title}</strong><p>{children}</p></div>;
}
