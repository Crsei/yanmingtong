import { useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import type { components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { useWorkspace } from '../../lib/workspace';
import { PageLink, Pager, Panel, QueryState } from '../../ui/Business';
import { minor, Status } from '../finance/Presentation';
import { Grid } from '../finance/shared';
import { Evidence, Field, PostingResult } from './ClaimView';
import { categoryName, claimPath, usePosting, type Claim, type FileView } from './data';
import { amountText } from './display';

type Item = components['schemas']['B4ImportReview'];
const needs: Record<Item['blockers'][number], string> = {
  held: '已纳入历史费用核对，不得重复结算',
  payee: '请核对教师账号并配置核准的收款关系',
  policy: '授课日缺少唯一有效的核准课时政策',
  currency: '核准政策币种不是人民币',
  amount: '原始课时费与核准计价不符，请核对原表和课时单价',
};

function QueueAction({ item, accepted }: {item: Item; accepted: (claim: Claim) => void}) {
  const { api } = useWorkspace();
  const action = usePosting();
  const [reason, setReason] = useState('');
  const [file, setFile] = useState<FileView | null>(null);
  const revise = item.state === 'rejected';
  const disabled = action.busy || action.uncertain;
  function submit(e: FormEvent) {
    e.preventDefault();
    if (disabled || (revise && (!reason.trim() || !file))) return;
    const body = { revision: item.revision, ...(revise && { reason: reason.trim(), evidenceId: file!.id }) };
    void action.post(async () => dataOrThrow(await api.POST('/finance/import-reviews/{id}/queue', { params: { path: { id: item.id } }, body })), accepted);
  }
  const form = <form className="biz-fields" onSubmit={submit}>
    {revise && <>
      <Field label="复核说明"><textarea required maxLength={2048} value={reason} onChange={e => setReason(e.target.value)} disabled={disabled}/></Field>
      <Evidence label="复核补充凭证" set={setFile} disabled={disabled}/>
    </>}
    <button type="submit" className="biz-primary" disabled={disabled || (revise && (!reason.trim() || !file))}>{revise ? '提交修订' : '送交独立核验'}</button>
    <PostingResult action={action}/>
  </form>;
  return revise ? <details><summary>补充材料并复核</summary>{form}</details> : form;
}

export function ImportReviews() {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const [receipt, setReceipt] = useState<Claim>();
  const preview = session.systemPreview || session.previewAdminBindingId;
  const query = useQuery({ queryKey: ['portal', 'payroll', 'import-reviews', cursor], queryFn: async ({ signal }) => {
    const rows = dataOrThrow(await api.GET('/finance/import-reviews', { params: { query: { limit: 26, cursor } }, signal })).items;
    return { items: rows.slice(0, 25), next: rows.length > 25 ? rows[24]!.id : undefined };
  } });
  return <Panel title="导入课时待处理" actions={<button type="button" className="text-action" disabled={query.isFetching} onClick={() => void query.refetch()}>刷新导入状态</button>}>
    {receipt && <p role="status">已送交另一位财务核验，尚未付款。 <PageLink to={claimPath(false,receipt.id)}>查看第 {receipt.revision} 版申报</PageLink></p>}
    <QueryState query={query}>{page => <>
      {page.items.length ? <>
        <p className="biz-note">{session.departmentName} · 本页 {page.items.length} 节 · {page.items.reduce((sum,r) => sum + r.minutes, 0)} 分钟 · 原始课时费 {amountText('CNY',page.items.reduce((sum,r) => sum + minor(r.amount), 0n))}</p>
        <p>导入后无需教师再申报。授课证明和参会截图可选。原始金额不是应付款；收款关系和核价符合要求后，仍由非收款人、非提交人的财务独立核验。</p>
        <Grid heads={['授课日期 / 编号','学生 / 老师','类别 / 时长','原始课时费','处理状态','下一步']}>
          {page.items.map(r => <tr key={r.id}>
            <th scope="row">{r.occurredOn}<small className="money-note">{r.reference}</small></th>
            <td className="money-copy">{r.studentName} / {r.teacherName}</td>
            <td>{r.entryCategory ?? categoryName(r.category)}<small className="money-note">{r.minutes} 分钟</small>
              {!r.hasProof && <small className="money-note">授课证明未提供</small>}
              {!r.hasAttendance && <small className="money-note">参会截图未提供</small>}
            </td>
            <td>{amountText('CNY',r.amount)}{r.approvedAmount && r.approvedCurrency && <small className="money-note">核价 {amountText(r.approvedCurrency,r.approvedAmount)}</small>}</td>
            <td className="money-copy">
              <Status state={r.state}>{r.state === 'rejected' ? '已驳回' : r.state === 'ready' ? '可送核验' : '待核对'}</Status>
              {r.reason && <small className="money-note">驳回原因：{r.reason}</small>}
              {r.blockers.map(k => <small className="money-note" key={k}>{needs[k]}</small>)}
            </td>
            <td>{r.claimId && <PageLink to={claimPath(false,r.claimId)}>查看核验记录</PageLink>}
              {!preview && r.canQueue && <QueueAction key={r.revision} item={r} accepted={setReceipt}/>}
              {!r.blockers.length && !r.canQueue && '请由非收款人处理'}
              {!!r.blockers.length && !r.claimId && '暂不能结算'}
            </td>
          </tr>)}
        </Grid>
      </> : <p className="biz-note">本页没有需要核对或修订的导入课时。已送核验的费用请查看统一授课报账记录。</p>}
      <Pager cursor={cursor} next={page.next} onChange={setCursor}/>
    </>}</QueryState>
  </Panel>;
}
