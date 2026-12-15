import type { LeadStatus } from './model';

// Both quoted amounts and fee statements use up to four decimal places.
export function units(amount: string) {
  const [whole, fraction = ''] = amount.split('.');
  return BigInt(whole + fraction.padEnd(4, '0'));
}

export function money(amount: string | bigint, currency: string) {
  const value = typeof amount === 'string' ? units(amount) : amount;
  const integer = (value / 10000n).toLocaleString('zh-CN');
  const fraction = (value % 10000n).toString().padStart(4, '0').replace(/0+$/, '');
  return `${currency === 'CNY' ? '¥' : `${currency} `}${integer}${fraction && `.${fraction}`}`;
}

export function statusTone(status: LeadStatus) {
  switch (status) {
    case '已签单': return 'green';
    case '暂缓跟进': return 'amber';
    case '放弃签单': return 'red';
    case '一咨': case '合同修改敲定': return undefined;
    default: return 'blue';
  }
}

export function LeadBadge({ status }: { status: LeadStatus }) {
  return <span className="badge" data-tone={statusTone(status)}>{status}</span>;
}
