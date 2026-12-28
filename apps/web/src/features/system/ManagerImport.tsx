import type { components } from '@yanmingtong/api-client';
import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import type { AdminRequest, Unit } from './EntryEditor';
import { ApiFailure, explain, type Problem } from '../../lib/api';
import { refreshSession } from '../../lib/session';
import styles from './ManagerImport.module.css';

const scopes = { all: '全部数据', roster: '仅导入名单', lessons: '仅导入授课' } as const;
type Scope = keyof typeof scopes;
type Report = components['schemas']['SystemImportResult'];
type Evidence = NonNullable<Report['rows'][number]['attachments']>[number];
type Outcome =
  | { kind: 'preview'; report: Report }
  | { kind: 'error'; message: string }
  | { kind: 'success'; report: Report; scope: Scope };

const MiB = 1024 * 1024;
function fileProblem(workbook: File | undefined, attachments: File[]) {
  if (workbook && (!/\.(xlsx|zip)$/i.test(workbook.name) || !workbook.size || workbook.size > 64 * MiB)) {
    return '请选择不超过 64 MiB 的非空 XLSX 工作簿或 ZIP 导入包。';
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
  const label = multiple ? '授课附件' : 'Excel 工作簿或 ZIP';
  const hint = multiple ? 'attachment-hint' : 'workbook-hint';
  return <div className={styles.picker}>
    <div className={styles.line}>
      <h3>{label}{multiple && <span className={styles.note}>（可多选）</span>}</h3>
      <label className={`button outline ${styles.choose}`}>
        {files.length ? '重新选择' : multiple ? '选择附件' : '选择文件'}
        <input ref={input} type="file" accept={multiple ? '.pdf,.png,.jpg,.jpeg' : '.xlsx,.zip'} multiple={multiple}
          aria-label={label} aria-describedby={hint} onChange={event => {
            const selected = event.currentTarget.files;
            if (!selected?.length) return;
            onChange(Array.from(selected));
            event.currentTarget.value = '';
          }} />
      </label>
    </div>
    <p id={hint} className={styles.note}>{multiple
      ? '表内已贴图的不用再传。也可在表中填文件名（含后缀，不填路径），在此选择同名图片或 PDF。'
      : '支持管理模板和单张老师月表；也可把一份 XLSX 和同名附件放入 ZIP。包内附件不能重名。'}</p>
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

function AttendanceNotice({ count }: { count: number }) {
  if (!count) return null;
  return <div className={styles.note}>
    <strong>{count} 节课未提供参会截图</strong>。截图选填，不影响登记或送审。未进入申报的导入课次可在「学生与授课 → 授课明细」或通过原表补交。
  </div>;
}

function evidenceLabel(file: Evidence) {
  return file.kind === 'attendance' ? '参会时间截图' : '授课凭证';
}

function ImagePreview({ file, caption, close }: { file: Evidence; caption: string; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null);
  useLayoutEffect(() => {
    const node = dialog.current!;
    node.showModal();
    return () => node.close();
  }, []);
  return <dialog ref={dialog} className={styles.viewer} aria-label={evidenceLabel(file)} onCancel={close}>
    <div className={styles.line}>
      <h3>{evidenceLabel(file)}</h3>
      <button type="button" className="button outline" onClick={close}>关闭预览</button>
    </div>
    <p>{caption}</p>
    <img src={`data:image/jpeg;base64,${file.thumbnail}`} alt={evidenceLabel(file)} />
    <p className={styles.note}>{file.embedded ? '来自 Excel 内嵌图片' : file.name} · 预览已缩小，导入保留原件</p>
  </dialog>;
}

function ImportIssues({ report }: { report: Report }) {
  const { issues, digest, batchId } = report;
  if (!issues.length) return null;
  return <div className={styles.warning} role="alert">
    <strong>发现 {issues.length} 个问题。{batchId ? '已按预检结果处理。' : digest ? '仍可确认导入，忽略有误的选填项，跳过无法导入的行。' : '没有可写入的记录，请核对后重新预检。'}</strong>
    <ul className={styles.scroll} tabIndex={0} aria-label="预检问题">
      {issues.map(({ sheet, row, field, message }, i) => <li key={i}>
        <b>{[sheet, row > 0 && `第 ${row} 行`, field].filter(Boolean).join(' · ') || '本批次'}：</b>{message}
      </li>)}
    </ul>
  </div>;
}

function Preview({ report }: { report: Report }) {
  const [selected, select] = useState<{ file: Evidence; caption: string }>();
  const { rows, issues, created, skipped, pendingAttendance, supplemented } = report;
  const counts = new Map<string, { added: number; skipped: number; supplemented: number }>();
  for (const row of rows) {
    const count = counts.get(row.sheet) ?? { added: 0, skipped: 0, supplemented: 0 };
    if (row.skipped) count.skipped++;
    else if (row.attendance === 'supplemented') count.supplemented++;
    else count.added++;
    counts.set(row.sheet, count);
  }
  return <>
    <h2>{issues.length ? report.digest ? '预检完成，有提示' : '无可导入记录' : report.digest ? '预检通过' : '全部跳过'}</h2>
    <p>待新增 {created} 条，跳过 {skipped} 条。{!!supplemented && `待补交 ${supplemented} 张参会截图，不新增课次。`}</p>
    <AttendanceNotice count={pendingAttendance} />
    {rows.some(r => r.duplicateName) && <div className={styles.warning} role="alert">
      请核对重名员工。以下行使用独立登录标识，不可仅凭姓名登录或关联：
      <ul>{rows.filter(r => r.duplicateName).map(r => <li key={r.row}>员工 · 第 {r.row} 行：{r.summary}</li>)}</ul>
    </div>}
    <ImportIssues report={report} />
    {!!rows.length && <>
      <ul className={styles.counts} aria-label="各表统计">
        {Array.from(counts, ([sheet, count]) => <li key={sheet}><b>{sheet}</b>　新增 {count.added} · 跳过 {count.skipped}{!!count.supplemented && ` · 补证 ${count.supplemented}`}</li>)}
      </ul>
      <ul className={styles.scroll} tabIndex={0} aria-label="逐行预览">
        {rows.map(({ sheet, row, summary, skipped, attendance, attachments }, i) => <li className={styles.row} key={i}>
          <span>{sheet} · 第 {row} 行</span>
          <span className={skipped ? 'badge' : 'badge unread'}>{skipped ? '跳过' : attendance === 'supplemented' ? '补证' : '待新增'}</span>
          <div className={styles.detail}>
            {summary}
            {attachments && <div className={styles.evidence}>
              {attachments.map(file => file.thumbnail
                ? <button type="button" key={file.kind} aria-label={`查看第 ${row} 行${evidenceLabel(file)}`}
                    onClick={() => select({ file, caption: `第 ${row} 行 · ${summary}` })}>
                    <img src={`data:image/jpeg;base64,${file.thumbnail}`} alt={evidenceLabel(file)} loading="lazy" />
                    <span>{evidenceLabel(file)}<small>{file.embedded ? '表内图片' : file.name}</small></span>
                  </button>
                : <span key={file.kind}>{evidenceLabel(file)} · PDF · {file.name}</span>)}
            </div>}
          </div>
        </li>)}
      </ul>
      {selected && <ImagePreview {...selected} close={() => select(undefined)} />}
    </>}
  </>;
}

type Employee = { id: string; name: string; identifier: string };

export default function ManagerImport({ request: adminRequest, csrfToken, departmentName }: { request: AdminRequest; csrfToken: string; departmentName?: string }) {
  const [scope, setScope] = useState<Scope>('all');
  const [workbook, setWorkbook] = useState<File>();
  const zipped = !!workbook && /\.zip$/i.test(workbook.name);
  const [attachments, setAttachments] = useState<File[]>([]);
  const [unit, setUnit] = useState('');
  const [teacher, setTeacher] = useState('');
  const namesId = useId();
  const client = useQueryClient();
  const units = useQuery({ queryKey: ['system', 'importUnits'], enabled: scope !== 'roster', gcTime: 0,
    queryFn: async (): Promise<Unit[]> => (await adminRequest('admin/units')).json() });
  const department = departmentName ? units.data?.[0]?.code ?? '' : unit;
  const people = useQuery({ queryKey: ['system', 'recordStaff', department], enabled: scope !== 'roster' && !!department, gcTime: 0,
    queryFn: async (): Promise<Employee[]> => (await adminRequest(`admin/recordStaff?department=${encodeURIComponent(department)}`)).json() });
  const [pending, setPending] = useState<'check' | 'commit'>();
  const [outcome, setOutcome] = useState<Outcome>();
  const request = useRef<AbortController | null>(null);
  const feedback = useRef<HTMLDivElement>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const report = outcome?.kind === 'preview' ? outcome.report : undefined;
  const digest = report?.digest;
  const skipped = report && !report.issues.length && !digest;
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
    setUnit(''); setTeacher('');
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
    if (scope !== 'roster') {
      if (department) body.set('department', department);
      if (teacher.trim()) body.set('teacher', teacher.trim());
      for (const file of attachments) body.append('attachment', file);
    }
    if (commit && digest) body.set('digest', digest);
    try {
      const result = await postImport(body, csrfToken, controller.signal);
      if (controller.signal.aborted) return;
      if (commit && result.batchId) {
        if (scope !== 'lessons') {
          // A roster upload can create the department needed by the next monthly sheet.
          void client.invalidateQueries({ queryKey: ['system', 'importUnits'] });
          void client.invalidateQueries({ queryKey: ['system', 'recordStaff'] });
        }
        clearFiles();
        setOutcome({ kind: 'success', report: result, scope });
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
        <p className={styles.note}>每批最多 500 行，可新增 100 名员工。预检有提示也可确认导入；有误的选填项留空，关键数据不明确的行跳过。</p>
        {departmentName && <p className={styles.note}>仅可导入「{departmentName}」的员工、学生和课次。负责人、财务岗位和跨部门关联由超级管理员办理。</p>}
      </div>
      <div className={styles.actions}>
        <a className="button outline" href="/templates/manager-import.xlsx" download="研明通-批量导入模板.xlsx">下载 Excel 模板</a>
        <a className="text-action" href="/templates/manager-example.xlsx" download="研明通-批量导入示例.xlsx">下载示例</a>
        <a className="text-action" href="/templates/manager-month.xlsx" download="研明通-老师月表示例.xlsx">下载老师月表示例</a>
        <a className="text-action" href="/templates/manager-pictures.zip" download="研明通-含图示例.zip">下载含图示例包</a>
      </div>
    </header>
    {outcome?.kind !== 'success' && <fieldset disabled={!!pending} className={styles.inputs}>
      <div className={styles.scope} role="radiogroup" aria-label="导入范围">
        <strong>导入范围</strong>
        {(Object.keys(scopes) as Scope[]).map(value => <label key={value}>
          <input type="radio" name="importScope" value={value} checked={scope === value} onChange={() => {
            setOutcome(undefined); setScope(value); if (value === 'roster') setAttachments([]);
          }} />{scopes[value]}
        </label>)}
      </div>
      <p className={styles.note}>{scope === 'roster'
        ? '只读取部门与专业、员工、学生，不会导入任何课次或费用。'
        : scope === 'lessons' ? '读取授课表中的课次和非课时记录，不变更员工或学生。也可选择老师的单张月表。'
        : '可导入部门、员工、学生、授课和非课时记录。只交一张月表时，系统不会新建员工或学生。'}</p>
      {scope !== 'lessons' && <p className={styles.note}>员工登录标识可留空，系统分配备用工号。姓名唯一时可用姓名登录或关联学生、授课；重名请分别填写工号、手机号或邮箱。</p>}
      {scope !== 'roster' && <div className={styles.guide}>
          <p><b>按老师导入月表</b>　下方只补充表内空缺的部门和员工。学生在本部门同名时请填学号。类别可直接输入新名称。</p>
          <div className={styles.defaults}>
            <label>默认部门<select value={department} disabled={!!departmentName || units.isPending} onChange={e => {
              setOutcome(undefined); setUnit(e.target.value); setTeacher('');
            }}>
              {!departmentName && <option value="">使用表内部门</option>}
              {units.data?.map(item => <option key={item.code} value={item.code}>{item.name} · {item.code}</option>)}
            </select></label>
            <label>默认老师或员工<input list={namesId} value={teacher} maxLength={254} autoComplete="off" placeholder="唯一姓名、工号、手机号或邮箱" onChange={e => {
              setOutcome(undefined); setTeacher(e.target.value);
            }} /></label>
            <datalist id={namesId}>{people.data?.map(employee => <option key={employee.id} value={employee.identifier || employee.name}>{employee.name}</option>)}</datalist>
          </div>
          {(units.isError || people.isError) && <p role="alert">{explain(units.error ?? people.error)} <button type="button" className="text-action" onClick={() => void (units.isError ? units : people).refetch()}>重新加载选项</button></p>}
          <p className={styles.note}>时间段、分钟、课时、录屏和参会截图均选填。按日登记的学生课次可先留空时长，在「授课明细」补录后再结算。工资、报销等非课时记录填月份和金额。</p>
          <p className={styles.note}>新版表 I 列可填链接或贴授课凭证，J 列贴参会截图。每格一张 PNG 或 JPEG，浮动图片按左上角定位。含贴图最多 200 件，单件 ≤ 10 MiB。</p>
      </div>}
      <div className={styles.pickers}>
        <Picker files={workbook ? [workbook] : []} onChange={files => {
          setOutcome(undefined);
          setWorkbook(files[0]);
          if (files[0] && /\.zip$/i.test(files[0].name)) setAttachments([]);
        }} />
        {scope !== 'roster' && !zipped && <Picker multiple files={attachments} onChange={files => { setOutcome(undefined); setAttachments(files); }} />}
      </div>
      <p className={styles.note}>上传合计和 ZIP 解包后各 ≤ 64 MiB。{zipped && (scope === 'roster' ? '仅导入名单，不导入包内授课附件。' : '附件从 ZIP 读取，无需另选。')}</p>
      {problem && <p className="error-panel" role="alert">{problem}</p>}
    </fieldset>}
    {outcome && <div ref={feedback} tabIndex={-1} className={styles.feedback}>
      {outcome.kind === 'error' ? <p className="error-panel" role="alert">{outcome.message}</p>
        : outcome.kind === 'preview' ? <Preview report={outcome.report} />
        : <div role="status" className={styles.success}>
          <h2>导入成功</h2>
          <p>新增 {outcome.report.created} 条，跳过 {outcome.report.skipped} 条。{!!outcome.report.supplemented && `补交了 ${outcome.report.supplemented} 张参会截图。`}批次编号：{outcome.report.batchId}</p>
          {outcome.scope === 'roster' && <p>本次未导入授课和费用。要补录课次，请继续导入，选择「仅导入授课」并上传原表。</p>}
          {outcome.report.rows.some(r => r.sheet === '员工' && !r.skipped) && <p>请到「员工与权限」重置新员工的首次登录密码，并单独告知本人。</p>}
          {outcome.report.rows.some(r => r.sheet === '授课') && <p>到「学生与授课」选择业务部门，打开「学生详情」核对课次和费用。</p>}
          <AttendanceNotice count={outcome.report.pendingAttendance} />
          <ImportIssues report={outcome.report} />
        </div>}
    </div>}
    <footer className={styles.line}>
      {outcome?.kind === 'success' || skipped ? <button type="button" className={styles.primary} onClick={restart}>继续导入</button> : <>
        <p className={styles.note} role="status">{pending === 'commit' ? '正在导入，请勿离开当前页面。' : pending ? '正在预检，不会写入数据。'
          : digest ? '请核对明细和跳过的行。预检结果 15 分钟内有效，确认后仅写入可导入的记录。'
          : '预检不会写入数据。请在预检后核对明细，再确认导入。'}</p>
        <div className={styles.actions}>
          <button type="button" className={digest ? 'button outline' : styles.primary} disabled={!!pending || !workbook || !!problem} onClick={() => submit(false)}>开始预检</button>
          <button type="button" className={digest ? styles.primary : 'button outline'} disabled={!!pending || !digest} onClick={() => submit(true)}>确认导入</button>
        </div>
      </>}
    </footer>
  </section>;
}
