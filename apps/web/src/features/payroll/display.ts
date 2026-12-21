import { subtotal } from '../finance/Presentation';
import type { Claim, Source } from './data';

export function approved(c: Claim) {
  return c.state==='verified' || c.state==='settling' || c.state==='settled';
}

export function amountText(currency: string, amount: string | bigint) {
  // Unit rates can carry more places than settlement amounts. Keep them exact.
  const raw = typeof amount==='bigint' ? subtotal('',amount).trim() : amount;
  const [whole='',fraction=''] = raw.split('.');
  const decimals = fraction.replace(/0+$/, '').padEnd(2,'0');
  return `${currency==='CNY'?'¥':currency+' '}${whole.replace(/\B(?=(\d{3})+$)/g, ',')}.${decimals}`;
}

export function payeeLabel(c: Claim | Source) {
  const name = c.lesson?.teacherId===c.payeeId && c.lesson.teacherName;
  return name || `收款人编号 ${c.payeeId.slice(0,8)}`;
}

export function studentLabel(c: Claim | Source) {
  const id = c.studentId ?? c.lesson?.studentId;
  return c.lesson?.studentName || (id ? `学员编号 ${id.slice(0,8)}` : '未关联学员');
}

export function timeSpan(l: NonNullable<Claim['lesson']>) {
  if (!l.startedAt || !l.endedAt) return '未登记起止时间';
  const nextDay = l.startedAt.slice(0,10)!==l.endedAt.slice(0,10);
  return `${l.startedAt.slice(11,16)}—${nextDay?`${l.endedAt.slice(5,10)} `:''}${l.endedAt.slice(11,16)}`;
}

export function unitsText(units: string) {
  return units.includes('.') ? units.replace(/0+$/, '').replace(/\.$/, '') : units;
}
