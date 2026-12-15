import type { ReactNode } from 'react';
import { PageLink } from './Business';
import './design.css';

type Metric = {
  label: string;
  value: ReactNode;
  note?: ReactNode;
  tone?: 'blue' | 'green' | 'red' | 'amber' | 'primary';
  to?: string;
};

export function Metrics({ items }: { items: readonly Metric[] }) {
  return <div className="metric-strip">
    {items.map(({ label, value, note, tone, to }) => {
      const content = <><span>{label}</span><strong>{value}</strong>{note != null && <small>{note}</small>}</>;
      return <div className="metric-item" key={label} data-tone={tone}>
        {to ? <PageLink className="metric-body" to={to}>{content}</PageLink> : <div className="metric-body">{content}</div>}
      </div>;
    })}
  </div>;
}

export function Notice({ tone = 'info', children }: { tone?: 'info' | 'success' | 'warning'; children: ReactNode }) {
  return <div className="biz-notice" role="note" data-tone={tone}>
    <svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="8" cy="8" r="6.5" />
      <path d={tone === 'success' ? 'M5 8l2 2 4-4' : tone === 'warning' ? 'M8 5v3.6M8 11h.01' : 'M8 7v4M8 5h.01'} />
    </svg>
    <div>{children}</div>
  </div>;
}
