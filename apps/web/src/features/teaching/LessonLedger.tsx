import { RecordingPassword } from '../../ui/RecordingPassword';
import { useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { dataOrThrow } from '../../lib/api';
import { DownloadFile, Pager, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { ExternalLink, lessonKinds } from './common';
import './lesson-ledger.css';
const clock = new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', hour: '2-digit', minute: '2-digit', hour12: false });


export function LessonLedger({ planId }: { planId: string }) {
  const { api, session } = useWorkspace();
  const [page, setPage] = useState<{ planId: string; cursor?: string }>({ planId });
  const cursor = page.planId === planId ? page.cursor : undefined;
  const preview = !!(session.systemPreview || session.previewAdminBindingId);
  const query = useQuery({
    queryKey: ['portal', session.bindingId, 'academic', 'planLessons', planId, cursor ?? ''],
    queryFn: async ({ signal }) => dataOrThrow(await api.GET('/academic/plans/{id}/lessons', {
      params: { path: { id: planId }, query: { cursor, limit: 20 } }, signal,
    })),
  });
  return <div className="lesson-ledger"><Panel title="完整课次历史" actions={<span className="badge" data-tone="blue">只读</span>}>
    <p className="biz-note">按授课日期由近到远排列，保留原始类别与实际时长。仅登记日期的课次不补造起止时间。</p>
    <QueryState query={query}>{data => <>
      {data.items.length ? <div className="table-scroll lesson-ledger-table" role="region" aria-label="课次历史" tabIndex={0}><table>
        <thead><tr><th scope="col">授课日期 / 时间</th><th scope="col">授课教师</th><th scope="col">课程类别</th><th scope="col">分钟 / 课时</th><th scope="col">授课内容</th><th scope="col">凭证 / 录屏</th></tr></thead>
        <tbody>{data.items.map(lesson => <tr key={lesson.id}>
          <td data-label="授课日期 / 时间"><time dateTime={lesson.occurredOn}>{lesson.occurredOn}</time>
            {lesson.startedAt && lesson.endedAt ? <small><time dateTime={lesson.startedAt}>{clock.format(new Date(lesson.startedAt))}</time>–<time dateTime={lesson.endedAt}>{clock.format(new Date(lesson.endedAt))}</time>（北京时间）</small> : <small>未登记具体时间</small>}</td>
          <td data-label="授课教师">{lesson.teacherName}</td>
          <td data-label="课程类别">{lesson.entryCategory || lessonKinds[lesson.category as keyof typeof lessonKinds] || '其他课程'}</td>
          <td data-label="分钟 / 课时">{lesson.minutes} 分钟<small>{Number(lesson.units).toFixed(2)} 课时</small>
            {lesson.cost && <small>{lesson.cost.verified ? '已核验费用' : '登记课时费'} {lesson.cost.currency} {lesson.cost.amount}</small>}
          </td>
          <td data-label="授课内容" className="lesson-ledger-content">{lesson.content || '未登记授课内容'}</td>
          <td data-label="凭证 / 录屏"><div className="lesson-ledger-links">
            {lesson.attendancePending && <span className="biz-note">参会时间截图未提供</span>}
            {preview && (lesson.proofFileId || lesson.proofUrl) ? <span className="biz-note">预览中不可打开附件或录屏</span> : <>
              {lesson.proofFileId && <DownloadFile id={lesson.proofFileId}>下载授课凭证</DownloadFile>}
              {lesson.proofUrl && <ExternalLink url={lesson.proofUrl}>查看课程录屏</ExternalLink>}
              {lesson.hasProofPassword && <RecordingPassword lessonId={lesson.id} />}
            </>}
            {!lesson.proofFileId && !lesson.proofUrl && <span className="biz-note">录屏或课程凭证未提供</span>}
          </div></td>
        </tr>)}</tbody>
      </table></div> : <Empty title={cursor ? '本页没有课次' : '暂无授课记录'}>{cursor ? '可返回首页查看最新记录。' : '本计划的已登记课次将在这里展示。'}</Empty>}
      <footer className="lesson-ledger-footer"><span role="status">本页 {data.items.length} 次授课</span>
        <Pager cursor={cursor} next={data.nextCursor} onChange={value => setPage({ planId, cursor: value })} />
      </footer>
    </>}</QueryState>
  </Panel></div>;
}
