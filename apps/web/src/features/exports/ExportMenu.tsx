import * as Dialog from '@radix-ui/react-dialog';
import type { components, Session } from '@yanmingtong/api-client';
import { useEffect, useRef, useState, type FormEvent } from 'react';
import { dataOrThrow } from '../../lib/api';
import { roleLabel } from '../../lib/roles';
import { useWorkspace } from '../../lib/workspace';
import { Notice } from '../../ui/Design';
import { Failure } from '../../ui/Feedback';
import { PeriodFields, uuidPattern, type Period } from '../finance/shared';
import './exports.css';

type Input = components['schemas']['WorkbookInput'];
type Kind = Input['kind'];
type Role = Session['role'];
const titles: Record<Kind, string> = {
  students: '学生名单', contracts: '合同', receipts: '收款', lessons: '课时', finance: '财务报表',
};
// Navigation only; the server rechecks the exact live binding on every export.
type Menu = [Kind, ...Kind[]];
const menus: Partial<Record<Role, Menu>> = {
  sales: ['students', 'contracts'],
  academic: ['students', 'lessons'],
  advisor: ['students', 'lessons'],
  teacher: ['lessons'],
  finance: ['students', 'contracts', 'receipts', 'lessons', 'finance'],
  director: ['students', 'contracts', 'lessons', 'finance'],
};

function scope(kind: Kind, role: Role) {
  switch (kind) {
    case 'students':
      return `${role === 'advisor' ? '仅本人当前负责' : role === 'sales' ? '仅本人签约' : '本部门'}的学生档案，每名学生一行。`;
    case 'contracts':
      return role === 'director' ? '本部门合同当前应收、已收、待收及到期日。'
        : `${role === 'sales' ? '仅本人签约' : '本部门'}的合同，按签约日筛选。已收、待收为当前余额。`;
    case 'receipts':
      return '本部门合同收款，按到账日筛选。每笔收款一行，含账户类型及收款公司，不含凭证。';
    case 'lessons': {
      const population = role === 'teacher' ? '本人当前任务中本人登记的课时' : role === 'advisor' ? '本人当前负责方案的课时'
        : role === 'finance' ? '本部门已提交申报的课时（不含草稿）' : '本部门课时';
      return `${population}，按授课日筛选。导出登记课时，不含结算金额或录屏。`;
    }
    case 'finance':
      return '本部门经营报表，分币种汇总。合同、收款、成本、支付分别按签约日、到账日、费用发生日、付款日统计，不含分红。';
  }
}

function ExportForm({ kinds }: { kinds: Menu }) {
  const { session, api } = useWorkspace();
  const [kind, setKind] = useState<Kind>(kinds[0]);
  const [period, setPeriod] = useState<Period>({});
  const [studentId, setStudentId] = useState('');
  const [busy, setBusy] = useState(false);
  const [sent, setSent] = useState(false);
  const [error, setError] = useState<unknown>();
  const request = useRef<AbortController | null>(null);
  useEffect(() => () => request.current?.abort(), []);
  const snapshot = kind === 'students' || (kind === 'contracts' && session.role === 'director');

  async function download(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (request.current) return;
    const controller = new AbortController();
    request.current = controller;
    setBusy(true); setSent(false); setError(undefined);
    const body: Input = { kind, ...(snapshot ? {} : period) };
    if (kind !== 'finance' && studentId) body.studentId = studentId;
    try {
      const blob = dataOrThrow(await api.POST('/exports/workbook', {
        body, parseAs: 'blob', cache: 'no-store', signal: controller.signal,
      }));
      controller.signal.throwIfAborted();
      if (!blob.size || blob.type !== 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet') {
        throw new Error('未收到工作簿');
      }
      const link = document.createElement('a');
      const url = URL.createObjectURL(blob);
      link.href = url;
      link.download = `研明通-${titles[kind]}-${snapshot ? '当前快照' : period.month ?? period.year ?? '全部期间'}.xlsx`;
      link.click();
      window.setTimeout(() => URL.revokeObjectURL(url), 1000);
      setSent(true);
    } catch (cause) {
      if (!controller.signal.aborted) setError(cause);
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setBusy(false);
    }
  }

  return <form className="workbook-form" onSubmit={download} onChange={() => { setSent(false); setError(undefined); }}>
    <div className="panel-heading">
      <Dialog.Title>导出 Excel</Dialog.Title>
      <Dialog.Close type="button" className="text-action">关闭</Dialog.Close>
    </div>
    <Dialog.Description>{session.departmentName} · {roleLabel(session.role)}。仅使用下方筛选条件，不沿用页面筛选或分页。</Dialog.Description>
    <fieldset disabled={busy}>
      <label className="biz-field">导出内容
        <select value={kind} onChange={e => { setKind(e.target.value as Kind); setPeriod({}); setStudentId(''); }}>
          {kinds.map(k => <option key={k} value={k}>{titles[k]}</option>)}
        </select>
      </label>
      <Notice>{scope(kind, session.role)}</Notice>
      {!snapshot && <div className="workbook-period"><PeriodFields period={period} onChange={setPeriod} /></div>}
      {kind !== 'finance' && <label className="biz-field">学生编号（选填）
        <input value={studentId} pattern={uuidPattern} maxLength={36} title="请输入完整的学生档案编号" placeholder="留空导出授权范围内全部学生" onChange={e => setStudentId(e.target.value.trim())} />
      </label>}
    </fieldset>
    <p className="biz-note">导出操作将记入审计日志。请妥善保管文件，不要通过公开链接分享。</p>
    {error != null && <Failure error={error} />}
    {sent && <p role="status">已发起下载，请在浏览器下载列表查看。</p>}
    <button type="submit" className="biz-primary" disabled={busy} aria-busy={busy}>{busy ? '正在生成…' : '下载 Excel 工作簿'}</button>
  </form>;
}

export default function ExportMenu() {
  const { session } = useWorkspace();
  const kinds = menus[session.role];
  if (!kinds || session.previewAdminBindingId) return null;
  return <Dialog.Root>
    <Dialog.Trigger className="tool-icon" title="导出 Excel" aria-label="导出 Excel">
      <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
        <path d="M12 3v12m-5-5 5 5 5-5M4 15v4a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-4" />
      </svg>
    </Dialog.Trigger>
    <Dialog.Portal container={document.getElementById('workspace-overlays')}>
      <Dialog.Overlay className="find-overlay" />
      <Dialog.Content className="find-content"><ExportForm kinds={kinds} /></Dialog.Content>
    </Dialog.Portal>
  </Dialog.Root>;
}
