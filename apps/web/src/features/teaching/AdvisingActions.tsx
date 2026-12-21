import { useState, type FormEvent, type ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, type Problem } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { field, kindName, useAppend, type Schema } from './common';
import './advising-actions.css';

type Profile = Schema['AdvisingProfile'];
async function saved(result: { error?: Problem; response: Response }) {
  if (result.error) throw new ApiFailure(result.response.status, result.error);
  if (result.response.status !== 204) throw new Error('未取得确定回执');
}

export function AdvisingEnrollment() {
  const { api, session } = useWorkspace();
  const preview = !!(session.systemPreview || session.previewAdminBindingId);
  const query = useQuery({ queryKey: ['portal', 'advising', 'access'], enabled: !preview,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/advising/entry-options', { signal })) });
  const action = useAppend();
  if (preview) return <Notice>只读预览：建档和新增派师须由获授权的学管本人办理。</Notice>;
  return <QueryState query={query}>{access => <section className="advisor-entry" aria-label="学管办理权限">
    <p className="biz-note">当前岗位：{access.canRegister ? '建档已授权' : '建档未授权'} · {access.canAssign ? '新增派师已授权' : '新增派师未授权'}。建档仅限授权专业，新生自动归本人负责。</p>
    {access.canRegister && <details className="panel"><summary>新增学生档案</summary>
      <form className="teach-form" aria-label="新增学生档案" onSubmit={(e: FormEvent<HTMLFormElement>) => {
        e.preventDefault(); const form = e.currentTarget, f = new FormData(form);
        void action.run(async () => {
          await saved(await api.POST('/advising/enrollments', { body: { name: field(f, 'name'), code: field(f, 'code'), major: field(f, 'major'), classType: field(f, 'classType'), targetSchool: field(f, 'targetSchool'), reason: field(f, 'reason') } }));
          return '学生档案已建立，已归本人负责。';
        }, () => form.reset());
      }}>
        <fieldset className="biz-fields" disabled={action.disabled}><legend className="sr-only">学生建档信息</legend>
          <label className="biz-field">学生姓名<input name="name" required maxLength={128} /></label>
          <label className="biz-field">学号（选填）<input name="code" maxLength={48} pattern="[^\s]+" /></label>
          <label className="biz-field">所属专业<select name="major" required={!access.canOmitMajor} defaultValue={access.majors.length === 1 ? access.majors[0]!.code : ''}><option value="" disabled={!access.canOmitMajor}>{access.canOmitMajor ? '暂不指定专业' : '请选择专业'}</option>{access.majors.map(m => <option key={m.code} value={m.code}>{m.name}</option>)}</select></label>
          <label className="biz-field">班型（选填）<input name="classType" maxLength={128} /></label>
          <label className="biz-field">目标院校（选填）<input name="targetSchool" maxLength={128} /></label>
          <label className="biz-field">建档依据<input name="reason" required maxLength={128} /></label>
        </fieldset>
        <p className="biz-note">请先搜索核对是否已有档案。同名不同人须填写不同学号；不能认领或转移已有学生。</p>
        {action.feedback}<button type="submit" className="biz-primary" disabled={action.disabled || (!access.canOmitMajor && !access.majors.length)}>确认建档</button>
      </form>
    </details>}
  </section>}</QueryState>;
}

const profileFields = { level: '层次', targetSchool: '目标院校', destination: '目标去向', entryDate: '入学日期', cohort: '届别', classType: '班型' } as const;
function ProfileForm({ profile, disabled, feedback, onSave }: {
  profile: Profile; disabled: boolean; feedback: ReactNode; onSave: (body: Schema['AdvisingProfileInput']) => void;
}) {
  return <details className="panel advisor-edit"><summary>完善升学档案</summary>
    <form key={profile.version} className="teach-form" aria-label="完善升学档案" onSubmit={(e: FormEvent<HTMLFormElement>) => {
      e.preventDefault(); const f = new FormData(e.currentTarget);
      const body = { version: profile.version, level: field(f, 'level'), targetSchool: field(f, 'targetSchool'), destination: field(f, 'destination'), entryDate: field(f, 'entryDate'), cohort: field(f, 'cohort'), classType: field(f, 'classType'), reason: field(f, 'reason') };
      onSave(body);
    }}>
      <p className="biz-note">仅修改当前本人负责规划的非敏感资料，保留历史版本。不修改学生姓名、学号、销售归属、合同原件、负责学管或交付状态。</p>
      <fieldset className="biz-fields" disabled={disabled}><legend className="sr-only">升学档案字段</legend>
        {Object.entries(profileFields).map(([key, label]) => <label className="biz-field" key={key}>{label}<input name={key} type={key === 'entryDate' ? 'date' : 'text'} maxLength={128} defaultValue={profile[key as keyof typeof profileFields]} /></label>)}
        <label className="biz-field">修改依据<input name="reason" required maxLength={128} /></label>
      </fieldset>
      {feedback}<button className="biz-primary" type="submit" disabled={disabled}>保存升学档案</button>
    </form>
  </details>;
}
function AssignmentForm({ planId, profile }: { planId: string; profile: Profile }) {
  const { api } = useWorkspace();
  const action = useAppend();
  const [kind, setKind] = useState('');
  if (!profile.canAssign) return <p className="biz-note">新增派师未授权或已撤销，请联系管理员核对当前岗位授权。</p>;
  const kinds = Array.from(new Set(profile.teachers.flatMap(t => t.kinds)));
  const teachers = profile.teachers.filter(t => t.kinds.includes(kind));
  return <details className="panel advisor-edit"><summary>新增派师</summary>
    <form className="teach-form" aria-label="新增派师" onSubmit={(e: FormEvent<HTMLFormElement>) => {
      e.preventDefault(); const form = e.currentTarget, f = new FormData(form);
      void action.run(async () => {
        await saved(await api.POST('/advising/plans/{id}/assignments', { params: { path: { id: planId } }, body: { teacherId: field(f, 'teacherId'), kind: kind as Schema['AdvisingAssignmentInput']['kind'], content: field(f, 'content'), target: field(f, 'target'), deadline: field(f, 'deadline') || undefined, reason: field(f, 'reason') } }));
        return '已新增授课任务，已通知负责老师。';
      }, () => { form.reset(); setKind(''); });
    }}>
      <p className="biz-note">仅新增当前规划的授课任务，可为同一学生安排多位老师。只列本部门、符合专业范围及授课资格的在岗老师；不替换原老师、状态或截止日期。</p>
      <fieldset className="biz-fields" disabled={action.disabled}><legend className="sr-only">新增派师信息</legend>
        <label className="biz-field">交付类别<select required value={kind} onChange={e => setKind(e.target.value)}><option value="" disabled>请选择类别</option>{kinds.map(k => <option key={k} value={k}>{kindName(k)}</option>)}</select></label>
        <label className="biz-field">负责老师<select name="teacherId" required key={kind} defaultValue="" disabled={!kind}><option value="" disabled>请选择老师</option>{teachers.map(t => <option key={t.id} value={t.id}>{t.name}</option>)}</select></label>
        <label className="biz-field">交付内容<textarea name="content" required maxLength={2048} /></label>
        <label className="biz-field">交付目标（选填）<textarea name="target" maxLength={2048} /></label>
        <label className="biz-field">截止日期（选填）<input name="deadline" type="date" /></label>
        <label className="biz-field">派师依据<input name="reason" required maxLength={128} /></label>
      </fieldset>
      {!profile.teachers.length && <p className="biz-note">当前没有符合范围及资格的老师，请联系管理员核对。</p>}
      {action.feedback}<button className="biz-primary" type="submit" disabled={action.disabled || !teachers.length}>确认新增派师</button>
    </form>
  </details>;
}
export function AdvisingPlanActions({ planId, mode }: { planId: string; mode: 'profile' | 'assignment' }) {
  const { api, session } = useWorkspace();
  const action = useAppend();
  const preview = !!(session.systemPreview || session.previewAdminBindingId);
  const query = useQuery({ queryKey: ['portal', 'advising', 'profile', planId], enabled: !preview,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/advising/plans/{id}/profile', { params: { path: { id: planId } }, signal })) });
  if (preview) return null;
  return <QueryState query={query}>{profile => mode === 'profile'
    ? <ProfileForm profile={profile} disabled={action.disabled} feedback={action.feedback} onSave={body => {
      void action.run(async () => {
        await saved(await api.PUT('/advising/plans/{id}/profile', { params: { path: { id: planId } }, body }));
        return '升学档案已保存。';
      }, () => {});
    }} />
    : <AssignmentForm planId={planId} profile={profile} />}</QueryState>;
}
