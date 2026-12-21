import { useRef, useState, type FormEvent } from 'react';
import { useMutation, useQuery, useQueryClient, type UseQueryResult } from '@tanstack/react-query';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { Panel, QueryState } from '../../ui/Business';
import { Notice } from '../../ui/Design';
import { AcademicDialog } from './AcademicDialog';
import { Field, ids, kinds, useKey, type S } from './shared';

type Attempt = { key: string; body: S['B2DeliveryReminderInput'] };
const clock = new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'medium' });

function useReminderHistory(id: string) {
  const { api } = useWorkspace();
  return useQuery({ queryKey: [...useKey(), 'deliveryReminders', id], staleTime: 0,
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/academic/deliveries/{id}/reminders', { params: ids(id), signal })),
  });
}

function History({ history }: { history: UseQueryResult<{ items: S['B2DeliveryReminder'][] }> }) {
  return <Panel title="催办记录" actions={<button type="button" className="text-action" disabled={history.isFetching} onClick={() => void history.refetch()}>刷新记录</button>}>
    <QueryState query={history}>{({ items }) => items.length ? <><p className="academic-count">共 {items.length} 次人工催办</p><ol className="academic-log">{items.map(r => <li key={r.id}>
      <strong><time dateTime={r.createdAt}>{clock.format(new Date(r.createdAt))}</time></strong>
      <p>{r.body}</p>
      <small>交付版本 {r.deliveryVersion}</small><small>接收教师绑定：{r.teacherBindingId}</small><small>发送教务绑定：{r.senderBindingId}</small>
    </li>)}</ol></> : <p className="biz-note"><strong>暂无人工催办</strong> · 自动截止提醒不计入此处。</p>}</QueryState>
  </Panel>;
}

export function DeadlineHistory({ id }: { id: string }) {
  const history = useReminderHistory(id);
  return <History history={history} />;
}

export function DeliveryReminders({ delivery, row, close }: { delivery: S['B2Delivery']; row?: S['B2OverviewItem']; close: () => void }) {
  const { api } = useWorkspace();
  const cache = useQueryClient();
  const key = useKey();
  const [base] = useState(delivery);
  const [body, setBody] = useState('');
  const active = useRef(false);
  const historyKey = [...key, 'deliveryReminders', delivery.id];
  const history = useReminderHistory(delivery.id);
  const send = useMutation({
    mutationFn: async (attempt: Attempt) => dataOrThrow(await api.POST('/academic/deliveries/{id}/reminders', {
      params: { path: { id: delivery.id }, header: { 'Idempotency-Key': attempt.key } }, body: attempt.body,
    })),
    retry: false,
    onSettled: async (_, error) => {
      const refreshDelivery = error instanceof ApiFailure && [401, 403, 404, 409].includes(error.status);
      await cache.invalidateQueries({ queryKey: refreshDelivery ? key : historyKey });
      active.current = false;
    },
  });
  const uncertain = send.isError && (!(send.error instanceof ApiFailure) || send.error.status >= 500);
  const stale = base.version !== delivery.version || base.teacherBindingId !== delivery.teacherBindingId;
  const unavailable = delivery.completed ? '交付已完成，不能再催办。' : !delivery.teacherBindingId ? '暂无有效指派，请先分配教师。'
    : stale ? '交付或教师指派已更新，请收起并重新打开催办，核对最新信息。' : null;
  const blocked = send.isPending || send.isSuccess || !!unavailable || !history.isSuccess || !body.trim();

  function submit(e: FormEvent) {
    e.preventDefault();
    if (active.current) return;
    // Never rebuild a lost request from a refreshed delivery or an edited draft.
    if (uncertain) {
      active.current = true;
      send.mutate(send.variables);
    } else if (!blocked && base.teacherBindingId) {
      active.current = true;
      send.mutate({ key: crypto.randomUUID(), body: { expectedVersion: base.version, teacherBindingId: base.teacherBindingId, body: body.trim() } });
    }
  }

  return <AcademicDialog title={`提交催办 · ${delivery.content}`} close={close} pending={send.isPending || uncertain}>
    <section className="academic-reminder-target" aria-label="关联交付">
      <header>
        {row && <span className="academic-avatar" aria-hidden="true">{row.studentName.slice(-2)}</span>}
        <strong>{row?.studentName || `学生 ${delivery.studentId.slice(0, 8)}`}</strong>
        <span className="badge" data-tone={row?.alert === 'overdue' ? 'red' : row?.alert === 'near' ? 'amber' : 'green'}>{delivery.status || '未填状态'}</span>
      </header>
      <strong>{kinds[delivery.kind]} · {delivery.content}</strong>
      <p>{delivery.target}</p>
      <p>交付 DDL：{delivery.deadline || '未设置'} · 版本 {delivery.version}</p>
      {row?.latestLesson ? <p>最近上课 · <time dateTime={row.latestLesson}>{clock.format(new Date(row.latestLesson))}</time></p>
        : row?.latestLessonOn && <p>最近上课 · <time dateTime={row.latestLessonOn}>{row.latestLessonOn}</time>（未登记具体时间）</p>}
      {row?.latestFollowUp && <p>学管回访 · {row.latestFollowUp} {row.contactResult} {row.feedback}</p>}
    </section>
    <div className="academic-reminders">
      {send.isSuccess ? <p role="status">催办已受理。教师仍有权限时将收到通知。</p> : <form onSubmit={submit}>
        {send.isError && <p role="alert" className="error-panel">{explain(send.error)}</p>}
        {unavailable && !uncertain ? <p role="status">{unavailable}</p> : <>
          <div className="academic-pair"><span>接收教师绑定</span><div>{!stale && row?.teacherName && <strong>{row.teacherName} · </strong>}{base.teacherBindingId}</div></div>
          <div className="academic-pair"><span>催办渠道</span><strong className="academic-channel">站内通知</strong></div>
          <Field label="催办说明"><textarea required rows={4} maxLength={2048} value={body} disabled={send.isPending || uncertain}
            placeholder="请说明需要跟进的交付事项" onChange={e => setBody(e.target.value)} /></Field>
        </>}
        <History history={history} />
        <Notice tone="info">仅发给当前受配教师，不改变交付状态、截止日期或自动提醒。</Notice>
        {(!unavailable || uncertain) && <>
          {uncertain && <p role="alert">发送结果未确认。按原请求重试可取回回执，不会重复催办。</p>}
          <div className="biz-actions">
            <button type="button" className="button outline" disabled={send.isPending || uncertain} onClick={close}>取消</button>
            <button type="submit" className="biz-primary" disabled={!uncertain && blocked}>
              {uncertain ? '按原请求重试' : send.isPending ? '正在提交…' : '发送催办'}
            </button>
          </div>
        </>}
      </form>}
      {send.isSuccess && <History history={history} />}
    </div>
  </AcademicDialog>;
}
