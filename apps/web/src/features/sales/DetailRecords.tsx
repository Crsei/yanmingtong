import type { components } from '@yanmingtong/api-client';
import type { Dispatch, SetStateAction } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { DownloadFile } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import type { Lead } from './model';
import { LeadBadge, money } from './Presentation';
import styles from './SalesLeadDetail.module.css';

export function ImportedContractFacts({ lead, className }: { lead: Lead; className: string }) {
  const { session } = useWorkspace();
  return <dl className={className}>
    <div><dt>合同编号</dt><dd>{lead.contractNumber || lead.contractId}</dd></div>
    <div><dt>业务部门</dt><dd>{lead.businessDepartment}</dd></div>
    <div><dt>签署日期</dt><dd>{lead.signedOn}</dd></div>
    <div><dt>合同金额</dt><dd>{lead.contractAmount && money(lead.contractAmount, lead.currency)}</dd></div>
    <div><dt>客户姓名</dt><dd>{lead.customerName}</dd></div>
    <div><dt>销售负责人</dt><dd>{lead.salesId === session.userId ? session.displayName : lead.salesId}</dd></div>
    <div><dt>项目</dt><dd>{lead.project}</dd></div>
    <div><dt>院校 / 专业</dt><dd>{lead.schoolMajor || '—'}</dd></div>
    <div><dt>来源渠道</dt><dd>{lead.source || '—'}</dd></div>
    <div><dt>博主</dt><dd>{lead.bloggerName || '—'}</dd></div>
    <div><dt>中介</dt><dd>{lead.intermediary || '—'}</dd></div>
    <div><dt>转介绍人</dt><dd>{lead.referrer || '—'}</dd></div>
    {lead.originalFileId && lead.departmentId === session.departmentId &&
      <div><dt>合同原件</dt><dd><DownloadFile id={lead.originalFileId}>下载合同原件</DownloadFile></dd></div>}
  </dl>;
}

export function FollowRecords({ records }: { records: components['schemas']['Follow'][] }) {
  if (!records.length) return <Empty title="暂无跟进记录">此客户尚无已登记的跟进。</Empty>;
  return <ol className={`sales-records ${styles.records}`}>{records.map(item => <li key={item.id}>
    <div className={styles.recordHeading}><LeadBadge status={item.status}/><span>版本 {item.version}</span>
      <time dateTime={item.createdAt}>{new Date(item.createdAt).toLocaleString('zh-CN', { hour12: false })}</time></div>
    <p className={styles.note}>{item.note}</p><small className="sales-note">记录人 ID：{item.actorId}</small>
  </li>)}</ol>;
}

export function CandidateRecords({ items }: { items: components['schemas']['Candidate'][] }) {
  if (!items.length) return <Empty title="没有匹配的学生">当前销售负责的学生中，没有与此客户姓名或网名匹配的记录。</Empty>;
  return <ul className={styles.records}>{items.map(student => <li key={student.studentId}>
    <strong>{student.customerName}</strong><p>网名：{student.nickname || '未填写'}</p><small>学生 ID：{student.studentId}</small>
  </li>)}</ul>;
}

export function DetailPager({ cursors, setCursors, next, busy, label }: {
  cursors: string[]; setCursors: Dispatch<SetStateAction<string[]>>; next?: string; busy: boolean; label: string;
}) {
  if (!cursors.length && !next) return null;
  return <nav className="pager" aria-label={`${label}分页`}>
    <button className="button outline" type="button" disabled={busy || !cursors.length} onClick={() => setCursors(values => values.slice(0, -1))}>上一页</button>
    <span>第 {cursors.length + 1} 页</span>
    <button className="button outline" type="button" disabled={busy || !next} onClick={() => next && setCursors(values => [...values, next])}>下一页</button>
  </nav>;
}
