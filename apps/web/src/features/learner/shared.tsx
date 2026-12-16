import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { ApiFailure, dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Failure } from '../../ui/Feedback';

export type StudentSchema = components['schemas'];
export const learnerKey = ['portal', 'learner'] as const;
export function useDashboard() {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...learnerKey, 'dashboard'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/student/me/dashboard', { signal })) });
}
export function useResults() {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...learnerKey, 'admissions'], queryFn: async ({ signal }) => dataOrThrow(await api.GET('/student/me/admissions', { signal })) });
}

// Wait for a fresh read after a conflict or an indeterminate response. Never replay a write automatically.
export function useLearnerWrite<T>(perform: (input: T) => Promise<string>) {
  const { session } = useWorkspace();
  const cache = useQueryClient();
  const refresh = () => cache.invalidateQueries({ queryKey: learnerKey });
  const change = useMutation({ mutationFn: perform, retry: false, onSuccess: refresh });
  const mustReview = change.isError && (!(change.error instanceof ApiFailure) || [401, 403, 404, 409].includes(change.error.status) || change.error.status >= 500);
  return { submit: change.mutate, busy: change.isPending, locked: session.systemPreview || change.isPending || mustReview,
    feedback: change.isError ? <><Failure error={change.error} />{mustReview && <p className="biz-note">请先核对最新记录，不要重复提交。 <button className="button outline" type="button" onClick={async () => { await refresh(); change.reset(); }}>刷新并核对</button></p>}</>
      : change.isSuccess ? <p role="status">{change.data}</p> : null };
}

const labels: Record<string, string> = {
  paper: '论文', patent: '专利', portfolio: '作品集', competition: '竞赛', writing: '文书', interview: '进面', other: '其他',
  summer_camp: '夏令营', pre_admission: '预推免', lecture: '讲座', material: '资料', skills: '技能课', text: '文本资料',
  submitted: '已投递', interviewed: '已面试', offered: '获得录取', rejected: '未获录取', withdrawn: '已撤回',
  admitted: '已录取', not_admitted: '未录取', academic: '教务', teacher: '老师', advisor: '学管',
  fee_reduced: '费减完成', school_complete: '学校流程完成', accepted: '已受理', published: '已公开', granted: '已授权',
};
export const label = (value: string) => labels[value] ?? value;
export const taskKind = (kind: string) => kind === 'interview' ? '面试' : label(kind);
const dateTime = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'short' });
export function Stamp({ value }: { value: string }) { return <time dateTime={value}>{dateTime.format(new Date(value))}</time>; }
export const categories = ['paper', 'patent', 'portfolio', 'competition'] as const;
export function FrozenNotice() { return <p className="biz-note" role="note">升学档案已归档，不能新增或修改记录；仍可撤回个人材料共享。</p>; }
