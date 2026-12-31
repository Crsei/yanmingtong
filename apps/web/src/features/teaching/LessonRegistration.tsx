import { useState, type FormEvent, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, QueryState } from '../../ui/Business';
import { Empty, Failure } from '../../ui/Feedback';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { Facts, LessonTimeFields, TeachingDialog, field, kindName, nonHourlyOnly, safeUrl, useAppend, useLessonTime, useOverview, type Schema } from './common';
import { LessonCategory } from './LessonCategory';

export const lessonUnits = (value: string) => Number(value).toFixed(2);
interface LessonAction {
  disabled: boolean;
  feedback: ReactNode;
  run: (command: () => Promise<string>, reset: () => void) => Promise<void>;
}
type DraftProps = { task?: Schema['B3Task']; action: LessonAction; done: () => void };

function localDay() {
  const date = new Date();
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`;
}
function LessonFields({ delivery, action, done }: { delivery: Schema['B3Delivery']; action: LessonAction; done: () => void }) {
  const { api } = useWorkspace();
  const [occurredOn, setOccurredOn] = useState(localDay);
  const timing = useLessonTime(occurredOn);
  const [hours, setHours] = useState('');
  const [category, setCategory] = useState(delivery.category ?? '');
  const [proof, setProof] = useState<Schema['FileView'] | null>(null);
  const [attendance, setAttendance] = useState<Schema['FileView'] | null>(null);
  const [proofPending, setProofPending] = useState(false);
  const [attendancePending, setAttendancePending] = useState(false);
  const [warning, setWarning] = useState('');
  const { minutes, startedAt, endedAt } = timing;
  const nonHourly = nonHourlyOnly.includes(category);
  const quantity = Number(hours);
  const actualHours = String(quantity);
  const validHours = quantity > 0 && quantity <= 24 && quantity === Number(quantity.toFixed(2));
  const validQuote = !!occurredOn && !!category && !nonHourly && !!minutes && validHours && !timing.error;
  const quote = useQuery({
    queryKey: ['portal', 'teaching', 'lesson-quote', delivery.id, occurredOn, category, minutes, actualHours],
    enabled: validQuote,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/teaching/tasks/{id}/lesson-quote', {
      params: { path: { id: delivery.id }, query: { occurredOn, category, minutes, actualHours } }, signal,
    })),
  });
  const quoteBlocked = quote.error instanceof ApiFailure && [403, 404].includes(quote.error.status);
  const waiting = proofPending || attendancePending;
  function submit(e: FormEvent<HTMLFormElement>) {
    e.preventDefault(); setWarning('');
    if (action.disabled || waiting || quoteBlocked || timing.error) return;
    const form = new FormData(e.currentTarget);
    const content = field(form, 'content');
    const proofUrl = field(form, 'proofUrl');
    const proofPassword = String(form.get('proofPassword') ?? '');
    const percent = field(form, 'percent');
    const serviceProgress = field(form, 'serviceProgress');
    const remark = field(form, 'remark');
    if (!validQuote || !content) { setWarning('请填写授课日期、课程内容、课程类别、上课分钟和实际课时。'); return; }
    if (percent && (!Number.isInteger(Number(percent)) || Number(percent) < 0 || Number(percent) > 100)) { setWarning('完成百分比须为 0–100 的整数，也可留空。'); return; }
    if (proofUrl && !safeUrl(proofUrl)) { setWarning('请填写不含用户名和密码的可信 HTTP(S) 录屏或网盘链接。'); return; }
    if (proofPassword && (!proofUrl || !proofPassword.trim())) { setWarning('填写录屏密码时请提供对应链接，密码不能仅含空格。'); return; }
    if (!attendance) { setWarning('请上传参会时间截图并等待确认。'); return; }
    const body: Schema['B3LessonInput'] = {
      occurredOn, minutes, actualHours, category, content, attendanceFileId: attendance.id,
      ...(proofPassword && { proofPassword }),
      ...(startedAt && { startedAt }), ...(endedAt && { endedAt }), ...(proof && { proofFileId: proof.id }), ...(proofUrl && { proofUrl }),
      ...(remark && { remark }), ...(serviceProgress && { serviceProgress }), ...(percent !== '' && { percent: Number(percent) }),
    };
    void action.run(async () => {
      const receipt = dataOrThrow(await api.POST('/teaching/tasks/{id}/lessons', { params: { path: { id: delivery.id } }, body }));
      return `已登记授课记录，记录编号：${receipt.id}`;
    }, done);
  }
  return <form className="teach-form teacher-editor teacher-lesson-editor" onSubmit={submit}>
    <fieldset className="biz-fields" disabled={action.disabled}>
      <legend className="sr-only">本次授课</legend>
      <label className="biz-field">授课日期<input name="occurredOn" type="date" required value={occurredOn} onChange={e => setOccurredOn(e.target.value)} /></label>
      {delivery.templatePriced ? <label className="biz-field">课程类别<input name="category" value={category} readOnly/><small>已从合同交付物带入</small></label> : <LessonCategory value={category} onChange={setCategory} />}
      {nonHourly && <p className="error-panel teacher-field-wide" role="alert">「{category}」不计课时，请改用页面的「非课时记录」登记。</p>}
      <label className="biz-field teacher-field-wide">课程内容<textarea name="content" required maxLength={2048} placeholder="填写本次实际指导内容" /></label>
      <p className="biz-note teacher-field-wide">时间段选填，结束早于开始按次日计算。上课分钟可由时段算出，也可手动调整。费用按下方手填的实际课时计算。</p>
      <LessonTimeFields timing={timing} label="上课分钟" className="biz-field" />
      {timing.summary && <p className="biz-note" aria-live="polite">{timing.summary}</p>}
      {timing.error && <p className="error-panel teacher-field-wide" role="alert">{timing.error}</p>}
    </fieldset>
    <section className="teacher-quote" aria-label="本次授课费用预估" aria-live="polite" aria-busy={quote.isFetching}>
      <Facts rows={[
        ['实际课时（小时）', <div className="biz-field"><input aria-label="实际课时（小时）" name="actualHours" type="number" required min="0.01" max="24" step="0.01" inputMode="decimal" placeholder="例如 1.5" value={hours} onChange={e => setHours(e.target.value)} disabled={action.disabled} /></div>],
        ['教师单价', <output aria-label="教师单价">{quote.data?.rate != null ? `${quote.data.rate} ${quote.data.currency ?? ''} / 小时` : !validQuote ? '填写后预览' : quote.isFetching ? '核价中…' : '尚无可用单价'}</output>],
        ['本人费用', <output aria-label="本人费用">{quote.data?.amount != null ? `${quote.data.amount} ${quote.data.currency ?? ''}` : '待核定'}</output>],
      ]} />
      {hours && !validHours && <p className="error-panel" role="alert">实际课时请填写 0.01 至 24 小时，最多保留两位小数。</p>}
      {quote.data?.message && <p className="biz-note">{quote.data.message}</p>}
      {quote.data && !quote.data.message && quote.data.rate == null && <p className="biz-note">暂无可用教师单价，可先登记授课，费用待核定。</p>}
      {quote.isError && <><Failure error={quote.error} retry={() => void quote.refetch()} />{!quoteBlocked && <p className="biz-note">费用预览暂不可用，仍可登记授课；费用由后台核对。</p>}</>}
      <p className="biz-note">实际课时需手动填写，最多两位小数。单价按授课日期、老师和课程类别匹配，费用以财务复核为准。</p>
    </section>
    <fieldset disabled={action.disabled}>
      <legend>学生可见进度（选填）</legend>
      <label className="biz-field">学生可见进度<textarea name="serviceProgress" maxLength={2048} placeholder="留空使用本次课程内容，请勿填写内部备注" /></label>
      <label className="biz-field">完成百分比（选填，%）<input name="percent" type="number" min="0" max="100" step="1" inputMode="numeric" /></label>
    </fieldset>
    <fieldset disabled={action.disabled} className="teacher-proof">
      <legend>录屏链接、网盘链接、相关截图或本地录制文件（选填）</legend>
      <div className="teacher-recording-fields">
        <label className="biz-field">外部录屏链接<input name="proofUrl" type="url" maxLength={2048} placeholder="https:// 录屏或网盘链接" /></label>
        <label className="biz-field">录屏密码（选填）<input name="proofPassword" type="password" autoComplete="new-password" maxLength={128} placeholder="访问密码或提取码" /></label>
      </div>
      <PrivateUpload label="私有课程凭证" purpose="task_evidence" resourceId={delivery.id} onReady={setProof} onPendingChange={setProofPending} disabled={action.disabled} />
    </fieldset>
    <fieldset disabled={action.disabled} className="teacher-proof">
      <legend>参会时间截图（必填，独立于课程凭证）</legend>
      <PrivateUpload label="参会时间截图" purpose="task_evidence" resourceId={delivery.id} imageOnly required onReady={setAttendance} onPendingChange={setAttendancePending} disabled={action.disabled} />
    </fieldset>
    <fieldset disabled={action.disabled}>
      <label className="biz-field">内部备注（选填）<textarea name="remark" maxLength={512} placeholder="仅内部查看，不向学生展示" /></label>
    </fieldset>
    <p className="biz-note">请上传 PNG 或 JPEG 格式的参会时间截图。录屏链接仅使用可信网站，提交后不可修改。</p>
    {waiting && <p className="biz-note">请完成文件上传，或移除未完成的文件后重新选择。</p>}
    <button type="submit" className="biz-primary" disabled={action.disabled || waiting || !attendance || nonHourly || !!timing.error || quoteBlocked}>登记授课记录</button>
    {warning && <p className="error-panel" role="alert">{warning}</p>}{action.feedback}
  </form>;
}

function LessonChoices({ assignments, task, action, done }: DraftProps & { assignments: Schema['B3Delivery'][] }) {
  const { session } = useWorkspace();
  const [studentId, setStudentId] = useState(task?.delivery.studentId ?? '');
  const [deliveryId, setDeliveryId] = useState(task?.delivery.id ?? '');
  const students = new Map<string, Schema['B3Delivery']>();
  const tasks: Schema['B3Delivery'][] = [];
  for (const item of assignments) {
    if (item.projectOnly || item.teacherId !== session.userId || !item.studentId) continue;
    students.set(item.studentId, item);
    if (item.studentId === studentId) tasks.push(item);
  }
  const selected = tasks.find(item => item.id === deliveryId);
  return <>
    <fieldset className="biz-fields teacher-lesson-choices" disabled={action.disabled}>
      <legend className="sr-only">选择本人学生与任务</legend>
      <label className="biz-field">本人学生<select required value={studentId} onChange={e => { setStudentId(e.target.value); setDeliveryId(''); }}><option value="" disabled>选择本人负责的学生</option>{Array.from(students, ([id, student]) => <option key={id} value={id}>{student.studentName || '未填写姓名'} · {student.classType || '未填写班型'} · 档案编号 {id}</option>)}</select></label>
      <label className="biz-field">授课任务<select required value={selected?.id ?? ''} disabled={!studentId || action.disabled} onChange={e => setDeliveryId(e.target.value)}><option value="" disabled>选择本次授课任务</option>{tasks.map(item => <option key={item.id} value={item.id}>{kindName(item.kind)} · {item.content} · {item.deadline ? `截止 ${item.deadline}` : '未设截止日期'} · 任务编号 {item.id}</option>)}</select></label>
    </fieldset>
    {!students.size && <Empty title="暂无可登记的本人任务">教务分配任务后再登记授课，不可替其他老师登记。</Empty>}
    {selected && <LessonFields key={selected.id} delivery={selected} action={action} done={done} />}
  </>;
}
function LessonChoicesLoader(props: DraftProps) {
  const query = useOverview();
  return <QueryState query={query}>{data => <LessonChoices {...props} assignments={data.assigned} />}</QueryState>;
}

export function LessonRegistration({ task, assignments, label = '登记授课' }: {
  task?: Schema['B3Task']; assignments?: Schema['B3Delivery'][]; label?: string;
}) {
  const { session } = useWorkspace();
  const action = useAppend();
  const [open, setOpen] = useState(false);
  const [registered, setRegistered] = useState(false);
  const preview = session.systemPreview || session.previewAdminBindingId;
  const allowed = session.role === 'teacher' && !preview && (!task || task.delivery.teacherId === session.userId);
  const done = () => { setOpen(false); setRegistered(true); };
  if (task?.delivery.projectOnly) return <p className="biz-note">此交付物按项目结算，请登记交付进度，无需登记课时。</p>;
  return <div className="teacher-lesson-registration">
    {!open && action.feedback}
    <div className="teacher-entry-actions"><button type="button" className="biz-primary" disabled={!allowed || action.disabled} onClick={() => setOpen(true)}>{label}</button>
      {registered && <PageLink to="/teaching/settlements">前往个人财务中心申报 →</PageLink>}
    </div>
    {!allowed && <p className="biz-note">{preview ? '当前为只读预览，不可登记授课。' : '仅可登记当前身份本人负责的教学任务。'}</p>}
    {open && allowed && <TeachingDialog title="新增授课记录" onDismiss={() => setOpen(false)}>
      <p className="biz-note">选择本人学生和具体任务。只有月份和金额、没有授课时长的咨询、工资或报销等，请在「非课时记录」登记，不要补造时长。</p>
      {assignments ? <LessonChoices assignments={assignments} task={task} action={action} done={done} /> : <LessonChoicesLoader task={task} action={action} done={done} />}
    </TeachingDialog>}
  </div>;
}
