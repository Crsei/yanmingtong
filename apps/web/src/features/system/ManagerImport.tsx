import type { components } from '@yanmingtong/api-client';
import { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { ApiFailure, explain, type Problem } from '../../lib/api';
import { refreshSession } from '../../lib/session';
import styles from './ManagerImport.module.css';

type Scope = 'all' | 'roster';
type Report = components['schemas']['SystemImportResult'];
type Outcome =
  | { kind: 'preview'; report: Report }
  | { kind: 'error'; message: string }
  | { kind: 'success'; created: number; skipped: number; batchId?: string };

const MiB = 1024 * 1024;
function fileProblem(workbook: File | undefined, attachments: File[]) {
  if (workbook && (!/\.xlsx$/i.test(workbook.name) || !workbook.size || workbook.size > 4 * MiB)) {
    return '请选择不超过 4 MiB 的非空 .xlsx 工作簿。';
  }
  if (attachments.length > 200) return '一次最多选择 200 个授课附件。';
  let size = workbook?.size ?? 0;
  for (const file of attachments) {
    if (!/\.(pdf|png|jpe?g)$/i.test(file.name) || !file.size || file.size > 10 * MiB) {
      return `「${file.name}」不符合要求，请选择不超过 10 MiB 的非空 PDF、PNG 或 JPG/JPEG 文件。`;
    }
    size += file.size;
  }
  if (size > 64 * MiB) return '工作簿与附件合计不能超过 64 MiB。';
  return undefined;
}

async function postImport(body: FormData, csrfToken: string, signal: AbortSignal): Promise<Report> {
  const response = await fetch('/api/v1/system/imports', {
    method: 'POST', body, signal, headers: { 'X-CSRF-Token': csrfToken },
    credentials: 'same-origin', mode: 'same-origin', redirect: 'error', cache: 'no-store',
  });
  if (response.status === 200) return response.json();
  let problem: Problem | undefined;
  if (response.headers.get('content-type')?.includes('application/json')) {
    try { problem = await response.json(); }
    catch (error) { if (!(error instanceof SyntaxError)) throw error; }
  }
  if (!signal.aborted && (response.status === 401 || problem?.code === 'csrf_failed')) void refreshSession('replace');
  if (problem?.message) throw new ApiFailure(response.status, problem);
  throw new Error(`HTTP ${response.status}`);
}

function Picker({ multiple = false, files, onChange }: {
  multiple?: boolean; files: File[]; onChange: (files: File[]) => void;
}) {
  const input = useRef<HTMLInputElement>(null);
  const label = multiple ? '授课附件' : 'Excel 工作簿';
  const hint = multiple ? 'attachment-hint' : 'workbook-hint';
  return <div className={styles.picker}>
    <div className={styles.line}>
      <h3>{label}{multiple && <span className={styles.note}>（可多选）</span>}</h3>
      <label className={`button outline ${styles.choose}`}>
        {files.length ? '重新选择' : multiple ? '选择附件' : '选择工作簿'}
        <input ref={input} type="file" accept={multiple ? '.pdf,.png,.jpg,.jpeg' : '.xlsx'} multiple={multiple}
          aria-label={label} aria-describedby={hint} onChange={event => {
            const selected = event.currentTarget.files;
            if (!selected?.length) return;
            onChange(Array.from(selected));
            event.currentTarget.value = '';
          }} />
      </label>
    </div>
    <p id={hint} className={styles.note}>{multiple
      ? '在表中填写完整文件名（含扩展名），在这里选择同名原件。不要填路径或嵌入图片。PDF、PNG、JPG/JPEG，每个 ≤ 10 MiB，最多 200 个。'
      : '选择一个 .xlsx 文件（≤ 4 MiB）。保留前 4 行，从第 5 行填写，不使用公式、宏或压缩包。'}</p>
    {!!files.length && <ul className={styles.files} aria-label={`已选${label}`}>
      {files.map((file, index) => <li key={index} className={styles.line}>
        <bdi>{file.name}</bdi>
        <button type="button" className="text-action" aria-label={`移除 ${file.name}`} onClick={() => {
          onChange(files.filter((_, i) => i !== index));
          input.current?.focus();
        }}>移除</button>
      </li>)}
    </ul>}
  </div>;
}

function Preview({ report }: { report: Report }) {
  const { rows, issues, created, skipped } = report;
  const counts = new Map<string, { added: number; skipped: number }>();
  for (const row of rows) {
    const count = counts.get(row.sheet) ?? { added: 0, skipped: 0 };
    if (row.skipped) count.skipped++;
    else count.added++;
    counts.set(row.sheet, count);
  }
  return <>
    <h2>{issues.length ? '预检未通过' : created ? '预检通过' : '全部跳过'}</h2>
    <p>待新增 {created} 条，跳过 {skipped} 条。{!issues.length && !created && '没有需要导入的新记录。'}</p>
    {!!issues.length && <div className={styles.warning} role="alert">
      <strong>发现 {issues.length} 个问题，未写入任何数据。请修正后重新选择文件并预检。</strong>
      <ul className={styles.scroll} tabIndex={0} aria-label="预检问题">
        {issues.map(({ sheet, row, field, message }, i) => <li key={i}>
          <b>{[sheet, row > 0 && `第 ${row} 行`, field].filter(Boolean).join(' · ') || '本批次'}：</b>{message}
        </li>)}
      </ul>
    </div>}
    {!!rows.length && <>
      <ul className={styles.counts} aria-label="各表统计">
        {Array.from(counts, ([sheet, count]) => <li key={sheet}><b>{sheet}</b>　新增 {count.added} · 跳过 {count.skipped}</li>)}
      </ul>
      <ul className={styles.scroll} tabIndex={0} aria-label="逐行预览">
        {rows.map(({ sheet, row, summary, skipped }, i) => <li className={styles.row} key={i}>
          <span>{sheet} · 第 {row} 行</span>
          <span className={skipped ? 'badge' : 'badge unread'}>{skipped ? '跳过' : '待新增'}</span>
          <span>{summary}</span>
        </li>)}
      </ul>
    </>}
  </>;
}

export default function ManagerImport({ csrfToken }: { csrfToken: string }) {
  const [scope, setScope] = useState<Scope>('all');
  const [workbook, setWorkbook] = useState<File>();
  const [attachments, setAttachments] = useState<File[]>([]);
  const [pending, setPending] = useState<'check' | 'commit'>();
  const [outcome, setOutcome] = useState<Outcome>();
  const request = useRef<AbortController | null>(null);
  const feedback = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const report = outcome?.kind === 'preview' ? outcome.report : undefined;
  const digest = report && !report.issues.length && report.created > 0 ? report.digest : undefined;
  const skipped = report && !report.issues.length && !report.created;
  const problem = fileProblem(workbook, attachments);

  useLayoutEffect(() => () => request.current?.abort(), []);
  useLayoutEffect(() => {
    if (outcome) {
      feedback.current?.scrollIntoView({ block: 'start' });
      feedback.current?.focus({ preventScroll: true });
    }
  }, [outcome]);
  useEffect(() => {
    if (!digest || pending) return;
    const timer = window.setTimeout(() => {
      setOutcome({ kind: 'error', message: '预检已过期，请重新预检。' });
    }, 15 * 60 * 1000);
    return () => window.clearTimeout(timer);
  }, [digest, pending]);

  function clearFiles() {
    setWorkbook(undefined);
    setAttachments([]);
    setScope('all');
  }
  function restart() {
    clearFiles();
    setOutcome(undefined);
    heading.current?.focus();
  }
  async function submit(commit: boolean) {
    if (request.current || problem || !workbook || (commit && !digest)) return;
    const controller = new AbortController();
    request.current = controller;
    setPending(commit ? 'commit' : 'check');
    if (!commit) setOutcome(undefined);
    const body = new FormData();
    body.set('scope', scope);
    body.set('workbook', workbook);
    if (scope === 'all') for (const file of attachments) body.append('attachment', file);
    if (commit && digest) body.set('digest', digest);
    try {
      const result = await postImport(body, csrfToken, controller.signal);
      if (controller.signal.aborted) return;
      if (commit && !result.issues.length) {
        clearFiles();
        setOutcome({ kind: 'success', created: result.created, skipped: result.skipped, batchId: result.batchId });
      } else setOutcome({ kind: 'preview', report: result });
    } catch (error) {
      if (controller.signal.aborted) return;
      const message = commit && !(error instanceof ApiFailure)
        ? '未能确认导入结果，请先核对操作日志，不要重复提交。' : explain(error);
      setOutcome({ kind: 'error', message });
    } finally {
      request.current = null;
      if (!controller.signal.aborted) setPending(undefined);
    }
  }

  return <section className={`panel ${styles.root}`} aria-label="批量导入">
    <header className={styles.line}>
      <div>
        <h2 ref={heading} tabIndex={-1}>批量导入</h2>
        <p className={styles.note}>每批最多 500 行，可新增 100 名员工。相同记录复用或跳过，有冲突时整批不导入。</p>
      </div>
      <div className={styles.actions}>
        <a className="button outline" href="/templates/manager-import.xlsx" download="研明通-批量导入模板.xlsx">下载 Excel 模板</a>
        <a className="text-action" href="/templates/manager-example.xlsx" download="研明通-批量导入示例.xlsx">下载示例</a>
      </div>
    </header>
    {outcome?.kind !== 'success' && <fieldset disabled={!!pending} className={styles.inputs}>
      <div className={styles.scope} role="radiogroup" aria-label="导入范围">
        <strong>导入范围</strong>
        {(['all', 'roster'] as const).map(value => <label key={value}>
          <input type="radio" name="importScope" value={value} checked={scope === value} onChange={() => {
            setOutcome(undefined); setScope(value); setAttachments([]);
          }} />{value === 'all' ? '全部数据' : '仅导入名单'}
        </label>)}
      </div>
      <p className={styles.note}>{scope === 'all'
        ? '按需填写「部门与专业」「员工」「学生」「授课」，不用的表可留空。工作簿与附件合计 ≤ 64 MiB。'
        : '只读取「部门与专业」「员工」「学生」，忽略「授课」及附件。尚未备齐截图时可先导入名单。'}</p>
      <div className={styles.pickers}>
        <Picker files={workbook ? [workbook] : []} onChange={files => { setOutcome(undefined); setWorkbook(files[0]); }} />
        {scope === 'all' && <Picker multiple files={attachments} onChange={files => { setOutcome(undefined); setAttachments(files); }} />}
      </div>
      {problem && <p className="error-panel" role="alert">{problem}</p>}
    </fieldset>}
    {outcome && <div ref={feedback} tabIndex={-1} className={styles.feedback}>
      {outcome.kind === 'error' ? <p className="error-panel" role="alert">{outcome.message}</p>
        : outcome.kind === 'preview' ? <Preview report={outcome.report} />
        : <div role="status" className={styles.success}>
          <h2>{outcome.created ? '导入成功' : '全部跳过'}</h2>
          <p>新增 {outcome.created} 条，跳过 {outcome.skipped} 条。{outcome.batchId && `批次编号：${outcome.batchId}`}</p>
          {!!outcome.created && <p>如有新员工，请到「员工与权限」重置首次登录密码，并单独告知本人。</p>}
        </div>}
    </div>}
    <footer className={styles.line}>
      {outcome?.kind === 'success' || skipped ? <button type="button" className={styles.primary} onClick={restart}>继续导入</button> : <>
        <p className={styles.note} role="status">{pending === 'commit' ? '正在整批导入，请勿离开当前页面。' : pending ? '正在预检，不会写入数据。'
          : digest ? '请逐行核对，尤其是员工岗位和授权。预检结果 15 分钟内有效，确认后整批写入。'
          : '预检不会写入数据。请在预检通过后核对明细，再确认导入。'}</p>
        <div className={styles.actions}>
          <button type="button" className={digest ? 'button outline' : styles.primary} disabled={!!pending || !workbook || !!problem} onClick={() => submit(false)}>开始预检</button>
          <button type="button" className={digest ? styles.primary : 'button outline'} disabled={!!pending || !digest} onClick={() => submit(true)}>确认导入</button>
        </div>
      </>}
    </footer>
  </section>;
}
