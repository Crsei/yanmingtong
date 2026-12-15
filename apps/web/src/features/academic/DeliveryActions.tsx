import { Link } from '@tanstack/react-router';
import { PageLink } from '../../ui/Business';
import { deliveryPath, studentPath } from './shared';

type Action = 'reminders' | 'deadline' | 'adjust' | 'assign';
declare module '@tanstack/react-router' {
  interface HistoryState {
    deliveryOverlay?: { id: string; action: Action };
  }
}

// The masked link opens over the current report. Reloads and new tabs use the
// canonical detail route; no roster, search text or cached row is put into history.
export function DeliveryActionLink({ id, action, children }: { id: string; action: Action; children: string }) {
  return <Link to="." search state={{ deliveryOverlay: { id, action } }} resetScroll={false} aria-haspopup="dialog"
    mask={{ to: deliveryPath(id), hash: action === 'adjust' ? 'deadline' : action, unmaskOnReload: true }}>{children}</Link>;
}

export function DeliveryActions({ id, advisor, report }: { id: string; advisor?: string; report?: 'overview' | 'risk' | 'list' }) {
  const to = deliveryPath(id);
  return <div className="biz-actions academic-links">
    {report === 'overview' ? <DeliveryActionLink id={id} action="reminders">查看催办</DeliveryActionLink> : <PageLink to={`${to}#reminders`}>查看催办</PageLink>}
    {report ? <DeliveryActionLink id={id} action={report === 'list' ? 'deadline' : 'adjust'}>调整 DDL</DeliveryActionLink> : <PageLink to={`${to}#deadline`}>调整 DDL</PageLink>}
    {report ? <DeliveryActionLink id={id} action="assign">教师分配</DeliveryActionLink> : <PageLink to={`${to}#assign`}>教师分配</PageLink>}
    {advisor && <PageLink to={`${studentPath(advisor)}#advisor`}>更换学管</PageLink>}
  </div>;
}
