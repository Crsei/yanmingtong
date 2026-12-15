import { useEffect, useId, useRef, type ReactNode } from 'react';
import { PageLink } from '../../ui/Business';
import './finance.css';

// The API accepts four monetary decimal places. Keep comparisons and page
// subtotals in integer units; never round-trip an amount through Number.
export function minor(value: string) {
  const [whole = '', fraction = ''] = value.split('.');
  return BigInt(whole + fraction.padEnd(4, '0'));
}
export function subtotal(currency: string, units: bigint) {
  const digits = units.toString().padStart(5, '0');
  const decimal = digits.slice(-4).replace(/0{1,2}$/, '');
  return `${currency} ${digits.slice(0, -4)}.${decimal}`;
}

export function Status({ state, children }: {state: string; children: ReactNode}) {
  const tone = state === 'rejected' ? 'red' : state === 'settled' || state === 'received' ? 'green'
    : state === 'verified' || state === 'settling' ? 'blue' : 'amber';
  return <span className="badge" data-tone={tone}>{children}</span>;
}

export function MoneyDialog({ title, children, close, layout = 'detail', locked = false }: {
  title: string; children: ReactNode; close: () => void;
  layout?: 'drawer' | 'detail' | 'compact'; locked?: boolean;
}) {
  const ref = useRef<HTMLDialogElement>(null);
  const label = useId();
  useEffect(() => { ref.current?.showModal(); }, []);
  return <dialog ref={ref} className={layout === 'drawer' ? 'money-drawer' : 'money-dialog'}
    data-layout={layout} aria-labelledby={label} onClose={close}
    onCancel={event => { if (locked) event.preventDefault(); }}>
    <div className="page-heading">
      <h2 id={label}>{title}</h2>
      <button type="button" aria-label="关闭" disabled={locked} className="money-close" onClick={() => ref.current?.close()}>×</button>
    </div>
    {children}
  </dialog>;
}
const books = [
  ['settlements', '/finance/settlements', '月度结算'],
  ['teacher', '/finance/ledgers?scope=teacher', '老师个人账本'],
  ['department', '/finance/ledgers', '部门账本'],
  ['student', '/finance/ledgers?scope=student', '学生个人账本'],
  ['expense', '/finance/expenses', '其他支出'],
  ['patent', '/finance/patent-fees', '专利代理费'],
] as const;
export function BookNav({current}: {current: typeof books[number][0]}) {
  return <nav className="biz-tabs" aria-label="月度结算与账本">{books.map(([key, to, label]) =>
    <PageLink key={key} to={to} current={current === key}>{label}</PageLink>)}</nav>;
}
