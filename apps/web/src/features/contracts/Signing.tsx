import { useRef, useState, type FormEvent } from 'react';
import { useQuery } from '@tanstack/react-query';
import { useWorkspace } from '../../lib/workspace';
import { ApiFailure, dataOrThrow, explain } from '../../lib/api';
import { Pager, QueryState } from '../../ui/Business';
import { sumItems, TermsEditor, validateTerms, type Template } from './DeliveryTerms';
import { money } from '../sales/Presentation';
import { localDate, useSalesChoices } from '../sales/CreateSalesLead';
import { MajorPicker } from './PlanEditor';
import { Payments, Preview, amountPattern, decimal, totals, type Collection } from './Collections';
import { PrivateUpload } from '../../ui/PrivateUpload';
import type { Schema } from './data';

type Attempt = { key: string; body: Schema['SignInput']; fingerprint: string };
const fixed = ['论文', '作品集', '文书', '竞赛', '专利'];
type Item = Schema['DraftDelivery'];
type ServiceRow = Item & { category: string; rowKey: string };
const maxServices = 100;
const blankService = (category: string): ServiceRow => ({ category, content: '', rowKey: crypto.randomUUID() });
const incomplete = (row: ServiceRow) => !row.content.trim() || !row.deadline;
export function Signing({
  lead,
  plan,
  close,
  blocked,
  lockPlanner,
  reload,
  onSigned,
}: {
  lead: Schema['Lead'];
  plan: Schema['PlanView'];
  close: () => void;
  blocked: boolean;
  lockPlanner: (locked: boolean) => void;
  reload: () => Promise<void>;
  onSigned: (receipt: Schema['SignResult']) => void;
}) {
  const { api, session } = useWorkspace();
  const [cursor, setCursor] = useState<string>();
  const candidates = useQuery({
    queryKey: ['portal', 'sign-candidates', lead.id, cursor],
    staleTime: 0,
    queryFn: async ({ signal }) =>
      dataOrThrow(await api.GET('/sales/leads/{id}/candidates', { params: { path: { id: lead.id }, query: { cursor, limit: 20 } }, signal })),
  });
  const [choice, choose] = useState('');
  const [reason, setReason] = useState('');
  const [baseVersion, setBaseVersion] = useState(plan.version);
  const [file, setFile] = useState<Schema['FileView'] | null>(null);
  const [manualAmount, setAmount] = useState(lead.quotedAmount ?? '');
  const [profile, setProfile] = useState(plan.serviceProfile);
  const choices = useSalesChoices();
  const [templateId, selectTemplate] = useState('');
  const [drafts, setDrafts] = useState<Record<string, Template>>({});
  const templates = choices.data?.templates ?? [];
  const template = drafts[templateId];
  const major = choices.data?.majors.find((m) => m.name === template?.track);
  const amount = template ? decimal(sumItems(template.terms.items)) : manualAmount;
  const [evidence, setEvidence] = useState<Schema['FileView'] | null>(null);
  const [payment, setPayment] = useState<Collection>({
    accountType: '公户',
    company: '',
    evidenceId: '',
    installments: [{ time: '', amount: '', received: true }],
  });
  const [rows, setRows] = useState<ServiceRow[]>(() =>
    plan.deliveryItems.map(({ id, category, content, target, notes, deadline }, i) => ({
      id,
      rowKey: id,
      category: category || fixed.find((c) => content.includes(c)) || '交付 ' + (i + 1),
      content,
      target,
      notes,
      deadline,
    })),
  );
  const [currentCategory, setCategory] = useState(rows[0]?.category ?? '');
  const removed = useRef(new Map<string, ServiceRow[]>());
  const [custom, setCustom] = useState('');
  const [adding, setAdding] = useState(false);
  const categories = Array.from(new Set(rows.map((r) => r.category)));
  const labels = Array.from(new Set([...fixed, ...categories]));
  const selected = rows.filter((row) => row.category === currentCategory);
  function toggle(category: string) {
    if (!category) return;
    if (categories.includes(category)) {
      // A second click deselects the entire category. Restore its draft if reselected.
      removed.current.set(category, rows.filter((r) => r.category === category));
      const remaining = rows.filter((r) => r.category !== category);
      setRows(remaining);
      if (currentCategory === category) setCategory(remaining[0]?.category ?? '');
    } else {
      const services = removed.current.get(category) ?? [blankService(category)];
      if (rows.length + services.length > maxServices) {
        setError(`每份合同最多添加 ${maxServices} 项服务。`);
        return;
      }
      setCategory(category);
      setRows([...rows, ...services]);
    }
    setError('');
  }
  function amend(row: ServiceRow, patch: Partial<Pick<Item, 'content' | 'deadline'>>) {
    setRows(rows.map((r) => (r.rowKey === row.rowKey ? { ...r, ...patch } : r)));
    setError('');
  }
  function addService() {
    if (!currentCategory || rows.length >= maxServices) return;
    const at = rows.map((row) => row.category).lastIndexOf(currentCategory) + 1;
    setRows([...rows.slice(0, at), blankService(currentCategory), ...rows.slice(at)]);
    setError('');
  }
  const [date, setDate] = useState(localDate);
  const [busy, setBusy] = useState(false);
  const [uncertain, setUncertain] = useState(false);
  const [review, setReview] = useState(false);
  const [error, setError] = useState('');
  const attempt = useRef<Attempt | null>(null);
  const active = useRef(false);
  const changed = baseVersion !== lead.version && !uncertain && !blocked;
  const frozen = busy || uncertain || review || changed || blocked || session.systemPreview;

  async function submit(e?: FormEvent) {
    e?.preventDefault();
    if (session.systemPreview || active.current || blocked || review || changed) return;
    let current = attempt.current;
    if (!uncertain) {
      if (!candidates.isSuccess || !file || !evidence) {
        setError('请等待合同原件和收款凭证上传完成，并核对学生身份。');
        return;
      }
      if (!amountPattern.test(amount) || !/[1-9]/.test(amount)) {
        setError('合同金额必须为正数，最多四位小数。');
        return;
      }
      const { amount: sum, scheduled } = totals(amount, payment);
      if (sum !== scheduled || payment.installments.some((r) => !/[1-9]/.test(r.amount))) {
        setError('每笔金额必须大于零，各笔之和必须等于合同总额。');
        return;
      }
      const missing = rows.find(incomplete);
      if (template) {
        const issue = validateTerms(template.terms, true);
        if (issue || !major) {
          setError(issue || '请先在部门与专业中设置该专业的教务负责人。');
          return;
        }
      } else if (!rows.length || missing) {
        if (missing) setCategory(missing.category);
        setError(missing ? `请补齐「${missing.category}」下的服务名称和交付时间。` : '请至少选择一个交付类目。');
        return;
      }
      const matched = candidates.data.items.length > 0 || !!cursor;
      const student = matched ? choice : 'new';
      if (!student || (matched && !reason.trim())) {
        setError('存在同名候选，请核对学生身份并填写依据。');
        return;
      }
      if (student !== 'new' && !candidates.data.items.some((row) => row.studentId === student)) {
        setError('请重新核对本页候选学生。');
        return;
      }
      const expectedVersion = baseVersion;
      const body: Schema['SignInput'] = {
        expectedVersion,
        originalFileId: file.id,
        amount,
        currency: lead.currency,
        signedOn: date,
        matchReason: matched ? reason.trim() : '无同名或同网名候选，按客户编号新建档案',
        ...(student === 'new' ? { studentChoice: 'new' } : { studentChoice: 'existing', studentId: student }),
        collection: { ...payment, evidenceId: evidence.id },
        template,
        plan: {
          expectedVersion,
          serviceProfile: { ...profile, majorId: template ? major?.id : profile.majorId, majorName: undefined, advisorId: undefined },
          deliveryItems: template ? [] : rows.map(({ rowKey, ...item }) => item),
        },
      };
      const fingerprint = JSON.stringify(body);
      if (!current || current.fingerprint !== fingerprint) current = { key: crypto.randomUUID(), body, fingerprint };
      attempt.current = current;
    }
    if (!current) return;
    active.current = true;
    setBusy(true);
    lockPlanner(true);
    setError('');
    let keepLocked = false;
    try {
      const receipt = dataOrThrow(
        await api.POST('/sales/leads/{id}/sign', {
          params: { path: { id: lead.id }, header: { 'Idempotency-Key': current.key } },
          body: current.body,
        }),
      );
      keepLocked = true;
      setUncertain(false);
      onSigned(receipt);
    } catch (err) {
      setError(explain(err));
      if (!(err instanceof ApiFailure) || err.status >= 500) {
        keepLocked = true;
        setUncertain(true);
      } else {
        setUncertain(false);
        if (err.problem.code === 'template_changed') {
          await choices.refetch();
          setError('模板已更新。请重新选择最新版本，核对本次修改和分期金额。');
        } else if (['version_conflict', 'already_signed', 'idempotency_conflict'].includes(err.problem.code)) {
          setReview(true);
          keepLocked = true;
          await reload();
        } else if ([401, 403, 404].includes(err.status)) {
          await reload();
          await candidates.refetch();
        }
      }
    } finally {
      active.current = false;
      setBusy(false);
      lockPlanner(keepLocked);
    }
  }
  return (
    <form className="sign-form" onSubmit={submit}>
      <fieldset disabled={frozen} className={template ? 'templated-sign' : undefined}>
        <div className="sign-main">
          {lead.currency === 'CNY' && (
            <label className="sign-template">
              交付规则模板
              <select
                aria-label="交付规则模板"
                value={templateId}
                onChange={(e) => {
                  const selected = templates.find((t) => t.id === e.target.value);
                  if (selected && !drafts[selected.id]) setDrafts({ ...drafts, [selected.id]: selected });
                  selectTemplate(e.target.value);
                  setError('');
                }}
              >
                <option value="">手动填写</option>
                {template && !templates.some((t) => t.id === template.id) && (
                  <option disabled value={template.id}>
                    {template.name}（旧版）
                  </option>
                )}
                {templates.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.track} · {t.name}　{money(sumItems(t.terms.items), 'CNY')}　V{t.version}
                  </option>
                ))}
              </select>
              {template && <small>修改分项价格会更新本单总额。切回手动填写可恢复原清单。</small>}
              {choices.isError && <small role="alert">模板加载失败，请刷新后重试。</small>}
            </label>
          )}
          <div className="sign-grid">
            <label>
              * 合同金额（{lead.currency === 'CNY' ? '元' : lead.currency}）
              <input
                required
                inputMode="decimal"
                readOnly={!!template}
                value={amount}
                onChange={(e) => setAmount(e.target.value.replaceAll(',', ''))}
              />
            </label>
            <label>
              * 班型
              <input
                required
                maxLength={128}
                value={profile.classType ?? ''}
                onChange={(e) => setProfile({ ...profile, classType: e.target.value })}
              />
            </label>
            {template ? (
              <label>
                * 专业
                <input readOnly value={template.track} />
                <small>{major ? '教务负责人 · ' + major.head : '请先设置该专业教务负责人'}</small>
              </label>
            ) : (
              <MajorPicker required value={profile.majorId} change={(majorId) => setProfile({ ...profile, majorId })} />
            )}
            <label>
              签署日期
              <input type="date" required value={date} onChange={(e) => setDate(e.target.value)} />
            </label>
          </div>
          <div className="sign-files">
            <div>
              <PrivateUpload
                purpose="contract_original"
                label="合同原件"
                resourceId={lead.id}
                picker={
                  <>
                    * 合同原件 <span>上传</span>
                  </>
                }
                onReady={setFile}
                disabled={frozen}
              />
              {file && <Preview id={file.id} />}
            </div>
            <div>
              <PrivateUpload
                purpose="sales_receipt"
                label="收款凭证"
                resourceId={lead.id}
                picker={
                  <>
                    * 收款凭证（文件或截图）<span>上传</span>
                  </>
                }
                onReady={setEvidence}
                disabled={frozen}
              />
              {evidence && <Preview id={evidence.id} />}
            </div>
          </div>
          <Payments value={payment} change={setPayment} total={amount} currency={lead.currency} />
          {!template && (
            <>
              <div className="sign-categories">
                <h3>* 选择交付类目（同步至教务）</h3>
                <div>
                  {labels.map((c) => (
                    <button type="button" key={c} aria-pressed={categories.includes(c)} onClick={() => toggle(c)}>
                      {c}
                    </button>
                  ))}
                  <button type="button" aria-label="新增类目" onClick={() => setAdding(!adding)}>
                    ＋
                  </button>
                </div>
                {adding && (
                  <div>
                    <input maxLength={40} aria-label="自定义类目" value={custom} onChange={(e) => setCustom(e.target.value)} />
                    <button
                      type="button"
                      disabled={!custom.trim() || labels.includes(custom.trim())}
                      onClick={() => {
                        toggle(custom.trim());
                        setCustom('');
                        setAdding(false);
                      }}
                    >
                      添加类目
                    </button>
                  </div>
                )}
                <small>已选类目：{categories.join('、') || '暂无'} · 共 {rows.length} 项服务</small>
                {currentCategory && (
                  <div className="sign-selected">
                    <h3>* 类目选择</h3>
                    {categories.map((category) => {
                      const items = rows.filter((row) => row.category === category);
                      return (
                        <button type="button" key={category} aria-pressed={category === currentCategory} onClick={() => setCategory(category)}>
                          {category} · {items.length}{items.some(incomplete) ? '' : ' ✓'}
                        </button>
                      );
                    })}
                  </div>
                )}
              </div>
              {currentCategory && (
                <div className="sign-services">
                  {selected.map((row, i) => (
                    <div key={row.rowKey} role="group" aria-label={`${currentCategory}服务 ${i + 1}`} className="sign-service">
                      {selected.length > 1 && (
                        <div className="sign-service-heading">
                          <strong>{currentCategory} · 服务 {i + 1}</strong>
                          <button type="button" className="text-action" aria-label={`删除第 ${i + 1} 项服务`}
                            onClick={() => {
                              setRows(rows.filter((r) => r.rowKey !== row.rowKey));
                              setError('');
                            }}>删除</button>
                        </div>
                      )}
                      <div className="sign-grid">
                        <label>
                          * 具体服务名称（同步至教务）
                          <input required maxLength={2048} value={row.content} onChange={(e) => amend(row, { content: e.target.value })} />
                        </label>
                        <label>
                          * 交付时间
                          <input type="date" required value={row.deadline ?? ''} onChange={(e) => amend(row, { deadline: e.target.value })} />
                        </label>
                      </div>
                    </div>
                  ))}
                  <button type="button" className="sign-add-service" disabled={rows.length >= maxServices} onClick={addService}>
                    {rows.length >= maxServices ? `已达 ${maxServices} 项服务上限` : '＋ 添加服务内容'}
                  </button>
                </div>
              )}
            </>
          )}
          <QueryState query={candidates}>
            {(page) =>
              page.items.length || cursor ? (
                <div className="sign-identity">
                  <strong>请核对同名学生，避免重复建档</strong>
                  {page.items.map((row) => (
                    <label key={row.studentId}>
                      <input type="radio" required name="identity" checked={choice === row.studentId} onChange={() => choose(row.studentId)} />{' '}
                      关联 {row.customerName} · {row.nickname} · {row.studentId.slice(0, 8)}
                    </label>
                  ))}
                  <Pager
                    cursor={cursor}
                    next={page.nextCursor}
                    onChange={(next) => {
                      choose('');
                      setCursor(next);
                    }}
                  />
                  <label>
                    <input type="radio" name="identity" required checked={choice === 'new'} onChange={() => choose('new')} /> 新建独立学生档案
                  </label>
                  <label>
                    身份核对依据
                    <input required maxLength={2048} value={reason} onChange={(e) => setReason(e.target.value)} />
                  </label>
                </div>
              ) : null
            }
          </QueryState>
        </div>
        {template && (
          <TermsEditor
            key={template.id}
            signing
            terms={template.terms}
            change={(terms) => setDrafts({ ...drafts, [template.id]: { ...template, terms } })}
          />
        )}
      </fieldset>
      {blocked && <p role="status">请先保存或放弃规划修改，并核对最新版本。</p>}
      {error && (
        <p role="alert" className="error-panel">
          {error}
        </p>
      )}
      {uncertain && (
        <div role="alert">
          <p>签约结果尚未确认。不会更换交易键；按原请求重试可取回已提交的签约回执。</p>
          <button className="button outline" type="button" disabled={busy} onClick={() => void submit()}>
            按原请求重试
          </button>
        </div>
      )}
      {(review || changed) && (
        <div>
          <p>请核对重新读取的客户与规划（当前版本 {lead.version}），不要重复签约。</p>
          <button
            type="button"
            className="button outline"
            disabled={busy || blocked}
            onClick={() => {
              setBaseVersion(lead.version);
              setReview(false);
              setError('');
              lockPlanner(false);
            }}
          >
            已核对最新记录
          </button>
        </div>
      )}
      <div className="biz-actions">
        <button type="button" className="button outline" disabled={busy || uncertain} onClick={close}>
          取消
        </button>
        <button type="submit" className="biz-primary" disabled={frozen || !candidates.isSuccess}>
          {busy ? '签单中…' : '确认签单'}
        </button>
      </div>
    </form>
  );
}
