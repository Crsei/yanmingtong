import { useQuery } from '@tanstack/react-query';
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { Loading } from '../../ui/Feedback';
import { PrivateUpload } from '../../ui/PrivateUpload';
import { LessonTimeFields, kindName, nonHourlyOnly, safeUrl, useLessonTime } from '../teaching/common';
import { LessonCategory } from '../teaching/LessonCategory';
import styles from './DirectEntry.module.css';

export type AdminRequest = (route: `admin/${string}`, body?: string) => Promise<Response>;
export type Unit = { id: string; code: string; name: string; majors: { code: string; name: string }[] };
export type Plan = {
  id: string; major: string; advisorName?: string; serviceStatus: string; classType: string; targetSchool: string;
  version: number; level: string; destination: string; entryDate?: string; cohort: string;
  deliveries: { id: string; teacherId: string; teacherName: string; kind: string; content: string; contractCategory?:string; projectOnly?:boolean }[];
};
export type Lesson = {
  id: string; studentId: string; studentName: string; studentCode: string; teacherName: string;
  teacherId?: string; planId?: string; deliveryId: string; content: string; category: string; serviceProgress: string;
  occurredOn: string; startedAt?: string; endedAt?: string; minutes?: number; units?: string;
  fee?: string; hourlyRate?: string; proofUrl?: string; proofFileId?: string; attendanceFileId?: string;
  quote?: { currency?: string; amount?: string }; claimed: boolean; correctedFrom?: string;
  imported: boolean; legacy: boolean; attendancePending: boolean;
  claimState?: string; claimAmount?: string; claimCurrency?: string;
};
type PlanEntry = {
  action: 'assignment' | 'lesson' | 'studentProfile'; studentId: string; name: string; code: string; plan: Plan; label: string;
};
export type Entry = { action: 'student' } | PlanEntry | { action: 'lessonCorrection'; original: Lesson }
  | { action: 'lessonAttendance'; original: Lesson } | { action: 'lessonDuration'; original: Lesson };
type Staff = {
  id: string; name: string; identifier: string; department: string; departmentName: string;
  role: 'advisor' | 'sales' | 'blogger' | 'teacher'; major: string; qualifications: string[];
};
type FormContext = {
  busy: boolean; close: () => void; error: string;
  save: (form: HTMLFormElement, extra: Record<string, unknown>) => void;
};
const titles = {
  student: '添加学生', studentProfile: '更正学生档案', assignment: '指派教师', lesson: '登记授课',
  lessonCorrection: '更正授课记录', lessonAttendance: '补传参会截图', lessonDuration: '补录授课时长',
};
const kinds = ['paper', 'portfolio', 'competition', 'patent', 'writing', 'interview', 'other'];

function EntryForm({ form, children, disabled, extra = {} }: {
  form: FormContext; children: ReactNode; disabled?: boolean; extra?: Record<string, unknown>;
}) {
  const { session } = useWorkspace();
  return <form autoComplete="off" onSubmit={event => {
    event.preventDefault();
    if (!disabled && !form.busy) form.save(event.currentTarget, extra);
  }}>
    <fieldset className={styles.fields} disabled={form.busy}>
      {children}
      <label className={styles.operator}>经办人<input value={session.displayName} readOnly /></label>
      {form.error && <p role="alert" className={`error-panel ${styles.wide}`}>{form.error}</p>}
      <div className={styles.footer}>
        <button className="button outline" type="button" onClick={form.close}>取消</button>
        <button className={styles.primary} type="submit" disabled={disabled}>{form.busy ? '正在提交…' : '确认提交'}</button>
      </div>
    </fieldset>
  </form>;
}

function staffName(person: Staff) {
  return `${person.name} · ${person.identifier} · ${person.departmentName}${person.major ? ` / ${person.major}` : ''}`;
}
function StudentFields({ staff, unit, form }: { staff: Staff[]; unit: Unit; form: FormContext }) {
  const [major, setMajor] = useState('');
  function person(role: 'advisor' | 'sales' | 'blogger', label: string) {
    const people = staff.filter(s => s.role === role && (role !== 'advisor' || (s.department === unit.code && (!s.major || s.major === major))));
    return <label>{label}<select name={`${role}Id`} defaultValue="">
      <option value="">{people.length ? '暂不关联' : '暂无可选人员'}</option>
      {people.map(s => <option key={s.id} value={s.id}>{staffName(s)}</option>)}
    </select></label>;
  }
  return <EntryForm form={form}>
    <p className={`${styles.note} ${styles.wide}`}>填写学生姓名即可建档并建立服务计划，无需先签合同。同名学生请填写不同的学号。</p>
    <label>学生姓名<input name="name" required maxLength={128} /></label>
    <label>学号<input name="code" maxLength={48} pattern="\s*\S+\s*" title="学号中间不能包含空白字符" placeholder="留空自动生成，同名时必填" /></label>
    <label>专业<select name="major" value={major} onChange={e => setMajor(e.target.value)}>
      <option value="">不指定专业</option>
      {unit.majors.map(m => <option key={m.code} value={m.code}>{m.name} · {m.code}</option>)}
    </select></label>
    {person('advisor', '学管')}
    {person('sales', '销售')}{person('blogger', '博主')}
    <p className={`${styles.note} ${styles.wide}`}>学管须符合本部门和专业范围。销售、博主可跨部门关联，不会获得额外查看权限。</p>
    <label>班型<input name="classType" maxLength={128} /></label>
    <label>目标院校<input name="targetSchool" maxLength={128} /></label>
    <label>服务状态<input name="serviceStatus" maxLength={128} placeholder="可留空" /></label>
  </EntryForm>;
}

function ProfileFields({ entry, form }: { entry: PlanEntry; form: FormContext }) {
  const { plan } = entry;
  return <EntryForm form={form} extra={{ version: plan.version, originalName: entry.name, originalCode: entry.code }}>
    <p className={`${styles.note} ${styles.wide}`}>姓名、学号属于学生本人，修改对该生所有计划生效。其他字段只更正当前计划，不改合同原件、销售归属或人员分配。</p>
    <label>学生姓名<input required name="name" maxLength={128} defaultValue={entry.name} /></label>
    <label>学号<input required name="code" maxLength={48} defaultValue={entry.code} pattern="\s*\S+\s*" /></label>
    <label>层次<input name="level" maxLength={128} defaultValue={plan.level} /></label>
    <label>目标院校<input name="targetSchool" maxLength={128} defaultValue={plan.targetSchool} /></label>
    <label>去向<input name="destination" maxLength={128} defaultValue={plan.destination} /></label>
    <label>入学日期<input name="entryDate" type="date" defaultValue={plan.entryDate} /></label>
    <label>届别<input name="cohort" maxLength={128} defaultValue={plan.cohort} /></label>
    <label>班型<input name="classType" maxLength={128} defaultValue={plan.classType} /></label>
  </EntryForm>;
}

function TeachingFields({ unit, entry, staff, form }: {
  unit: Unit; entry: PlanEntry; staff: Staff[]; form: FormContext;
}) {
  const [teacherId, chooseTeacher] = useState('');
  const [deliveryId, setDelivery] = useState('');
  const [kind, chooseKind] = useState('');
  const { plan } = entry;
  const teachers = staff.filter(s => s.role === 'teacher' && s.department === unit.code && (!s.major || s.major === plan.major));
  const teacher = teachers.find(s => s.id === teacherId);
  const assigned = plan.deliveries.filter(d => d.teacherId === teacherId);
  const picker = <>
    <label>授课教师<select required name="teacherId" value={teacherId} onChange={e => { chooseTeacher(e.target.value); setDelivery(''); }}>
      <option value="">请选择本部门教师</option>
      {teachers.map(s => <option key={s.id} value={s.id}>
        {staffName(s)}{plan.deliveries.some(d => d.teacherId === s.id) ? ' · 已指派' : ''}
      </option>)}
    </select></label>
    {!teachers.length && <p className={styles.warning}>没有符合专业范围的教师。请到「员工与权限」添加本部门课任老师，未指定专业的计划需选择覆盖整个部门的老师。</p>}
  </>;
  const qualifications = teacher?.qualifications ?? [];
  const qualified = qualifications.includes(kind);
  if (entry.action === 'lesson') return <LessonFields form={form} unit={unit} studentId={entry.studentId}
    picker={picker} teacher={teacher} assigned={assigned} deliveryId={deliveryId} setDelivery={setDelivery} />;
  return <EntryForm form={form} disabled={!qualified}>
    {picker}
    <label>交付类别<select required name="kind" value={kind} onChange={e => chooseKind(e.target.value)}>
      <option value="">请选择交付类别</option>{kinds.map(k => <option key={k} value={k}>{kindName(k)}</option>)}
    </select></label>
    {teacher && <Qualification qualifications={qualifications} kind={kind} />}
    <label className={styles.wide}>交付内容<textarea required name="content" rows={2} maxLength={2048} /></label>
    <label className={styles.wide}>交付目标<textarea name="target" rows={2} maxLength={2048} /></label>
    <label>交付截止日期<input type="date" name="deadline" /></label>
    <label>交付状态<input name="status" maxLength={128} placeholder="可留空" /></label>
    <p className={`${styles.wide} ${styles.note}`}>提交将新增一项交付任务，不会替换原有指派。</p>
  </EntryForm>;
}

function Qualification({ qualifications, kind }: { qualifications: string[]; kind: string }) {
  if (!qualifications.length || (kind && !qualifications.includes(kind))) return <p role="alert" className={styles.warning}>
    该教师尚未获得{kind ? `「${kindName(kind)}」` : '任何'}授课资格。请到「员工与权限」找到该教师，在对应岗位的「授课资格」中授予后再录入。
  </p>;
  return <p className={`${styles.note} ${styles.wide}`}>已授予资格：{qualifications.map(kindName).join('、')}</p>;
}

const mappedKinds = { 作品集: 'portfolio', 论文: 'paper', 专利: 'patent', 竞赛: 'competition' };

function cents(text: string) {
  if (!/^\d{1,10}(?:\.\d{1,2})?$/.test(text)) return;
  const [whole, decimal = ''] = text.split('.');
  return BigInt(whole + decimal.padEnd(2, '0'));
}

function clockOf(lesson: Lesson | undefined, field: 'startedAt' | 'endedAt') {
  if (!lesson?.startedAt || !lesson[field]) return '';
  const start = new Date(lesson.startedAt);
  const pad = (n: number) => String(n).padStart(2, '0');
  if (`${start.getFullYear()}-${pad(start.getMonth()+1)}-${pad(start.getDate())}` !== lesson.occurredOn) return '';
  const time = new Date(lesson[field]);
  if (field === 'endedAt' && time.getTime() - start.getTime() === 86400000) return '';
  return `${pad(time.getHours())}:${pad(time.getMinutes())}`;
}

function LessonFields({ unit, studentId, picker, teacher, assigned = [], deliveryId, setDelivery, form, original }: {
  unit: Unit; studentId: string; picker?: ReactNode; teacher?: Staff; assigned?: Plan['deliveries']; form: FormContext;
  deliveryId?: string; setDelivery?: (id: string) => void; original?: Lesson;
}) {
  const [category, setCategory] = useState(original?.category ?? '');
  const [date, setDate] = useState(original?.occurredOn ?? '');
  const [units, setUnits] = useState(original?.minutes && original.units !== (original.minutes / 60).toFixed(2) ? original.units ?? '' : '');
  const timing = useLessonTime(date, {
    initialStart: () => clockOf(original, 'startedAt'), initialEnd: () => clockOf(original, 'endedAt'),
    initialMinutes: original?.minutes?.toString(), units,
  });
  const [percent, setPercent] = useState('');
  const [rate, setRate] = useState(original?.hourlyRate ?? '');
  const [fee, setFee] = useState(original?.hourlyRate ? '' : original?.fee ?? '');
  const [url, setUrl] = useState(original?.proofUrl ?? '');
  const [proofFileId, setProof] = useState<string>();
  const [attendanceFileId, setAttendance] = useState<string>();
  const [proofPending, setProofPending] = useState(false);
  const [attendancePending, setAttendancePending] = useState(false);
  const nonHourly = nonHourlyOnly.includes(category);
  const categoryKind = !category || nonHourly ? '' : Object.hasOwn(mappedKinds, category) ? mappedKinds[category as keyof typeof mappedKinds] : 'other';
  const choices = assigned.filter(d => !d.projectOnly && (!d.contractCategory || d.contractCategory===category) && teacher?.qualifications.includes(d.kind) && (categoryKind === 'other' || d.kind === categoryKind));
  const task = choices.find(d => d.id === deliveryId);
  const kind = choices.length ? task?.kind ?? '' : categoryKind;
  const qualified = !!original || teacher?.qualifications.includes(kind);
  const { minutes } = timing;
  const hourly = cents(rate);
  const manual = cents(fee);
  // Multiply first, then round once to the nearest cent. Displayed units are not a billing input.
  const calculated = hourly && minutes ? (hourly * BigInt(minutes) + 30n) / 60n : undefined;
  const digits = calculated?.toString().padStart(3, '0');
  const amount = digits ? `${digits.slice(0, -2)}.${digits.slice(-2)}` : undefined;
  const priceError = (rate && !hourly) || (fee && manual === undefined) ? '时薪须大于零，课时费不能为负。整数部分最多十位，小数最多两位。'
    : manual !== undefined && calculated !== undefined && manual !== calculated ? `原金额须与时薪折算结果 ¥${amount} 一致，或清空其中一项。` : '';
  const upload = { purpose: 'lesson_evidence', resourceId: studentId, departmentId: unit.id, disabled: form.busy } as const;
  const waiting = proofPending || attendancePending;
  const invalidUrl = !!url.trim() && !safeUrl(url.trim());
  const pending = !original && !timing.duration && !units && !timing.start && !timing.end;
  const blocked = !categoryKind || !qualified || waiting || !!timing.error || invalidUrl || !!priceError || (!minutes && !pending);
  return <EntryForm form={form} disabled={blocked} extra={{
    category, minutes, startedAt: timing.startedAt, endedAt: timing.endedAt, percent: percent === '' ? undefined : Number(percent), proofFileId, attendanceFileId,
  }}>
    {original ? <p className={styles.warning}>仅更正这次课，教师和任务不变。原附件和截图保留在原记录中，新课次可按需重新上传。提交后新记录替代原课次参与统计与申报。</p>
      : <p className={`${styles.note} ${styles.wide}`}>不清楚上课时间和时长时可全部留空，保存后到「授课明细」补录。工资、奖金和报销请在「非课时记录」登记。</p>}
    {picker}
    <LessonCategory extras={assigned.flatMap(d=>d.contractCategory && !d.projectOnly ? [d.contractCategory] : [])} label="课时类别" placeholder="请选择课时类别" className="" value={category} onChange={value => { setCategory(value); setDelivery?.(''); }} />
    {nonHourly && <p className={styles.warning} role="alert">「{category}」不计课时，请改用页面的「非课时记录」登记。</p>}
    {teacher && !category && assigned.length > 0 && <p className={`${styles.note} ${styles.wide}`}>
      已指派：{[...new Set(assigned.map(d => (d.contractCategory || kindName(d.kind))+(d.projectOnly ? "（项目费）" : "")))].join('、')}。自定义类别可关联本人已有任务，核价和新派师资格按「其他」。
    </p>}
    {teacher && (choices.length ? <label className={styles.wide}>关联交付任务
      <select required name="deliveryId" value={task?.id ?? ''} onChange={e => setDelivery?.(e.target.value)}>
        <option value="">请选择该教师已指派的任务</option>
        {choices.map((d, i) => <option key={d.id} value={d.id}>{i + 1}. {kindName(d.kind)} · {d.content}</option>)}
      </select>
    </label> : qualified && <label className={styles.confirm} key={`${teacher.id}:${category}`}>
      <input type="checkbox" required />该教师暂无可关联的同类任务，确认随课创建「{kindName(kind)}」交付任务
    </label>)}
    {teacher && !nonHourly && <Qualification qualifications={teacher.qualifications} kind={kind} />}
    <label className={styles.wide}>授课内容<textarea required name="content" rows={2} maxLength={2048} defaultValue={original?.content} placeholder="记录本次授课内容和教学进展" /></label>
    <label>学生可见进度<textarea name="serviceProgress" rows={2} maxLength={2048} defaultValue={original && original.content !== original.serviceProgress ? original.serviceProgress : ''} placeholder="请勿包含内部说明" /></label>
    <label>完成百分比（%）<input type="number" min="0" max="100" step="1" value={percent} onChange={e => setPercent(e.target.value)} placeholder="留空沿用原进度" /></label>
    <p className={`${styles.note} ${styles.wide}`}>未填学生可见进度时，授课内容将同步给学生，请勿填写内部资料。百分比留空将沿用任务最新进度，新任务从 0% 开始。</p>
    <p className={`${styles.note} ${styles.wide}`}>时间段选填，结束早于开始按次日计算。实际分钟可另填，留空时先按课时换算，再按时段计算。时薪按实际分钟折算。</p>
    <div className={styles.times}>
      <label>授课日期<input type="date" name="occurredOn" required value={date} onChange={e => setDate(e.target.value)} /></label>
      <LessonTimeFields timing={timing} label="授课时长（分钟）" allowPending={!original} />
    </div>
    <label>实际课时（选填）<input name="units" type="number" min="0.01" max="9999.99" step="0.01" value={units} onChange={e => setUnits(e.target.value)} placeholder="留空按每 60 分钟折算" /></label>
    <p className={styles.summary} aria-live="polite">
      {pending ? <strong>待补时长 · 补录前不计入结算</strong> : minutes ? <strong>{Number(units || minutes / 60).toFixed(2)} 课时</strong> : '请填有效分钟或完整时段；暂不确定可将时间和课时全部留空。'}
      {timing.summary && ` · ${timing.summary}`}
    </p>
    {timing.error && <p role="alert" className={styles.warning}>{timing.error}</p>}
    <label>时薪（元）<input name="hourlyRate" type="text" inputMode="decimal" maxLength={24} value={rate} onChange={e => setRate(e.target.value)} placeholder="按每 60 分钟折算" /></label>
    <label>课时费原金额（元）<input name="fee" type="text" inputMode="decimal" maxLength={24} value={fee} onChange={e => setFee(e.target.value)} placeholder="有时薪可留空" /></label>
    {priceError ? <p role="alert" className={styles.warning}>{priceError}</p>
      : <p className={styles.summary} aria-live="polite">{amount ? <strong>折算课时费 ¥{amount} · </strong> : '时薪、原金额均可留空。'}仅登记原始金额，不直接入账，另由财务审核。</p>}
    <label className={styles.wide}>录屏链接或网盘链接（选填）<input name="proofUrl" type="url" maxLength={2048} value={url} onChange={e => setUrl(e.target.value)} placeholder="https:// 录屏或网盘链接" /></label>
    {invalidUrl && <p role="alert" className={styles.warning}>请使用不含用户名和密码的 HTTP(S) 录屏链接。</p>}
    <PrivateUpload {...upload} label="授课附件" onReady={file => setProof(file?.id)} onPendingChange={setProofPending} />
    <PrivateUpload {...upload} imageOnly label="参会时间截图" onReady={file => setAttendance(file?.id)} onPendingChange={setAttendancePending} />
    <p className={`${styles.wide} ${styles.note}`}>{waiting ? '请完成上传，或移除未确认的文件。' : '授课附件（相关截图、凭证或本地录制文件）和参会时间截图均选填。未提供资料仍可登记，须独立核验。'}</p>
  </EntryForm>;
}

function DurationFields({ lesson, form }: { lesson: Lesson; form: FormContext }) {
  const [minutes, setMinutes] = useState('');
  const [units, setUnits] = useState('');
  return <EntryForm form={form} extra={{ lessonId: lesson.id, minutes: Number(minutes), units: units || undefined }}>
    <div className={styles.wide}>
      <strong>{lesson.occurredOn} · {lesson.teacherName} · {lesson.category}</strong>
      <p className={styles.content}>{lesson.content}</p>
      <p className={styles.note}>补录后按实际分钟核价，沿用原课次和凭证。无需填写起止时间。</p>
    </div>
    <label>实际分钟<input required type="number" min="1" max="1440" step="1" value={minutes} onChange={e => setMinutes(e.target.value)} /></label>
    <label>实际课时（选填）<input type="number" min="0.01" max="9999.99" step="0.01" value={units} onChange={e => setUnits(e.target.value)} placeholder="留空按每 60 分钟折算" /></label>
  </EntryForm>;
}

function AttendanceFields({ lesson, unit, form }: { lesson: Lesson; unit: Unit; form: FormContext }) {
  const [attendanceFileId, setAttendance] = useState<string>();
  const [uploading, setUploading] = useState(false);
  return <EntryForm form={form} disabled={uploading || !attendanceFileId} extra={{ lessonId: lesson.id, attendanceFileId }}>
    <div className={styles.wide}>
      <strong>{lesson.occurredOn} · {lesson.category} · {lesson.minutes ? `${lesson.minutes} 分钟` : '待补时长'}</strong>
      <p className={styles.content}>{lesson.content}</p>
    </div>
    <div className={styles.wide}>
      <PrivateUpload purpose="lesson_evidence" resourceId={lesson.studentId} departmentId={unit.id} imageOnly
        label="参会时间截图" disabled={form.busy} onReady={file => setAttendance(file?.id)} onPendingChange={setUploading} />
    </div>
    <p className={styles.summary}>请核对截图中的参会人和时长。提交后仅补全本课次凭证，仍须财务独立核验，不会自动付款。</p>
  </EntryForm>;
}

export default function EntryEditor({ request, entry, unit, close, saved }: {
  request: AdminRequest; entry: Entry; unit: Unit; close: () => void; saved: (name: string, message: string) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const staff = useQuery({
    queryKey: ['system', 'entryStaff', unit.code], staleTime: 0, gcTime: 0,
    enabled: entry.action !== 'studentProfile' && !('original' in entry),
    queryFn: async (): Promise<Staff[]> => (await request(`admin/entryStaff?department=${encodeURIComponent(unit.code)}`)).json(),
  });
  useLayoutEffect(() => {
    const node = dialog.current!;
    node.showModal();
    return () => node.close();
  }, []);
  async function save(form: HTMLFormElement, extra: Record<string, unknown>) {
    const fields: Record<string, string> = {};
    for (const [key, value] of new FormData(form)) {
      if (typeof value === 'string' && value.trim()) fields[key] = value.trim();
    }
    const profile = entry.action === 'studentProfile' || entry.action === 'student';
    const name = profile ? fields.name : 'original' in entry ? entry.original.studentName : entry.name;
    const supplement = entry.action === 'lessonAttendance' || entry.action === 'lessonDuration';
    if (!name || (!profile && !supplement && !fields.content)) { setError('必填内容不能只包含空白。'); return; }
    const related = entry.action === 'student' || supplement ? {} : entry.action === 'lessonCorrection' ? {
      studentId: entry.original.studentId, planId: entry.original.planId, originalId: entry.original.id,
      deliveryId: entry.original.deliveryId, teacherId: entry.original.teacherId,
    } : { studentId: entry.studentId, planId: entry.plan.id };
    const data = supplement ? extra
      : { department: entry.action === 'studentProfile' ? undefined : unit.code, ...related, ...fields, ...extra };
    setError(''); setBusy(true);
    try {
      await request(`admin/${entry.action}`, JSON.stringify({ data }));
    } catch (cause) {
      setError(cause instanceof Error && !(cause instanceof TypeError) ? cause.message : '未能确认提交结果，请先核对操作日志，不要重复提交。');
      setBusy(false); return;
    }
    saved(name, entry.action === 'lesson' && !extra.minutes ? `${name} · 已登记，待补时长，暂不计入结算。` : `${name} · ${titles[entry.action]}已完成。`);
  }
  const form = { busy, error, save, close };
  const title = titles[entry.action];
  return <dialog ref={dialog} className={styles.dialog} aria-label={title} onCancel={e => { e.preventDefault(); if (!busy) close(); }}>
    <header>
      <h2>{title}</h2>
      <button type="button" aria-label="关闭" onClick={close} disabled={busy}>×</button>
    </header>
    <p className={styles.context}>{unit.name}{'original' in entry ? ` · ${entry.original.studentName}（${entry.original.studentCode}） · ${entry.original.teacherName}` :
      entry.action !== 'student' && ` · ${entry.name}（${entry.code}） · ${entry.label}`}</p>
    {entry.action === 'studentProfile' ? <ProfileFields entry={entry} form={form} />
      : entry.action === 'lessonDuration' ? <DurationFields lesson={entry.original} form={form} />
      : entry.action === 'lessonAttendance' ? <AttendanceFields lesson={entry.original} unit={unit} form={form} />
      : entry.action === 'lessonCorrection' ? <LessonFields original={entry.original} unit={unit} studentId={entry.original.studentId} form={form} />
      : staff.isError ? <div className="error-panel" role="alert">无法读取员工名单。<button type="button" className="button outline" onClick={() => void staff.refetch()}>重新加载</button></div>
      : staff.isPending ? <Loading>正在读取员工名单…</Loading>
        : entry.action === 'student' ? <StudentFields form={form} unit={unit} staff={staff.data} />
          : <TeachingFields form={form} unit={unit} staff={staff.data} entry={entry} />}
  </dialog>;
}
