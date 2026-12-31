import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';
import { useWorkspace } from '../../lib/workspace';
import { localDate } from '../sales/CreateSalesLead';
import { categoryName } from '../payroll/data';
import { money } from '../sales/Presentation';
import { sumItems, TermsEditor, validateTerms, type Template } from '../contracts/DeliveryTerms';
import type { AdminRequest, Unit } from './EntryEditor';
import './contract-rules.css';

const directions = { design: '设计', engineering: '理工', humanities: '文科' };
type Direction = keyof typeof directions;
type Rate = { version: string; rate: string; currency: string; minutes: number; from: string; until: string };
type Review = Rate & { state: 'pending' | 'approve' | 'reject'; reason?: string };
const rateStatus = { pending: '待财务复核', approve: '已核准', reject: '已驳回' };
function rateText(p: Rate) {
  return p.rate + ' ' + p.currency + ' / ' + p.minutes + ' 分钟';
}
function activeRate(r: Price) {
  const today = localDate();
  return r.rates.find((v) => v.state === 'approve' && v.from <= today && today < v.until);
}
function priceStatus(r: Price) {
  if (r.budgetId) return '已登记预算';
  if (!r.binding) return '待派师后核价';
  if (r.changed) return '需重新核价';
  if (r.method === 'project') return r.price ? money(r.price, 'CNY') + ' / 项' : '项目待核价';
  if (r.rates[0]?.state === 'pending') return '待财务复核';
  const approved = activeRate(r);
  if (approved) return rateText(approved);
  return r.hourly.length ? '按课时' : '待配置课时费';
}
type Price = {
  track?: Direction;
  hourly: (Rate & { id: string; track: Direction })[];
  rates: Review[];
  id: string;
  version: number;
  student: string;
  code: string;
  content: string;
  category: string;
  completed: boolean;
  binding?: string;
  teacher?: string;
  method: 'hourly' | 'project';
  projectOnly: boolean;
  revision: number;
  price?: string;
  approval?: string;
  changed: boolean;
  budgetId?: string;
  recipient?: string;
  policies: { id: string; category: string; version: string; from: string; until: string }[];
};
type Save = (route: 'deliveryTemplate' | 'deliveryPrice' | 'deliveryBudget', data: object) => Promise<void>;

function TemplateEditor({ initial, save }: { initial: Template; save: Save }) {
  const [t, set] = useState(initial);
  const error = validateTerms(t.terms, false);
  return (
    <div className="rule-editor">
      <label>
        模板名称
        <input value={t.name} maxLength={80} onChange={(e) => set({ ...t, name: e.target.value })} />
      </label>
      <TermsEditor terms={t.terms} change={(terms) => set({ ...t, terms })} />
      {error && <p role="alert">{error}</p>}
      <div className="rule-footer">
        <span>发布 V{t.version + 1} 后仅新签单使用新版本。</span>
        <button
          type="button"
          className="rule-save"
          disabled={!!error || !t.name.trim() || t === initial}
          onClick={() => void save('deliveryTemplate', { template: t })}
        >
          发布新版本
        </button>
      </div>
    </div>
  );
}

function PriceEditor({ row: r, save }: { row: Price; save: Save }) {
  const { session } = useWorkspace();
  const [method, choose] = useState(r.method);
  const [price, set] = useState(r.price ?? '');
  const [approval, reason] = useState('');
  const [occurredOn, day] = useState(localDate);
  const [policyId, policy] = useState('');
  const today = localDate();
  const initial = r.hourly.find((p) => p.from <= today && today < p.until) ?? r.hourly[0];
  const [selected, setSelected] = useState(initial?.id ?? '');
  const departmentRate = r.hourly.find((p) => p.id === selected);
  const [from, setFrom] = useState(initial && today >= initial.from && today < initial.until ? today : (initial?.from ?? ''));
  const [until, setUntil] = useState(initial?.until ?? '');
  const [hourlyPrice, setHourlyPrice] = useState('');
  const proposing = method === 'hourly' && !!hourlyPrice;
  const pending = r.rates.find((v) => v.state === 'pending');
  const key = { id: r.id, version: r.version, revision: r.revision, binding: r.binding };
  const policies = r.policies.filter((p) => p.from <= occurredOn && occurredOn < p.until);
  const selectedProject = policies.length === 1 ? policies[0]!.id : (policies.find((p) => p.id === policyId)?.id ?? '');
  if (r.budgetId)
    return (
      <p>
        已为 {r.recipient} 登记项目费预算 {money(r.price!, 'CNY')}，后续由财务核验。预算编号 {r.budgetId}
      </p>
    );
  if (!r.binding || !r.teacher) return <p>请先由教务分配符合该类目要求的老师。</p>;
  if (!session.departmentAdmin) return <p>由本部门负责人核定教师报酬。{r.rates[0] && rateStatus[r.rates[0].state]}</p>;
  return (
    <div className="rule-editor">
      {r.changed && <p>原教师为 {r.recipient}，请为当前教师重新核定结算方式与金额。</p>}
      <div className="rule-inputs">
        <label>
          结算方式
          <select
            aria-label="结算方式"
            value={method}
            disabled={r.projectOnly || !!pending}
            onChange={(e) => choose(e.target.value as Price['method'])}
          >
            <option value="project">按项目结算</option>
            {!r.projectOnly && <option value="hourly">按课时结算</option>}
          </select>
        </label>
        {method === 'hourly' && (
          <label>
            适用的部门课时费
            <select
              value={selected}
              disabled={!r.hourly.length}
              onChange={(e) => {
                const p = r.hourly.find((p) => p.id === e.target.value);
                setSelected(e.target.value);
                setFrom(p?.from ?? '');
                setUntil(p?.until ?? '');
                setHourlyPrice('');
              }}
            >
              {!r.hourly.length && <option value="">该类目尚未定价</option>}
              {r.hourly.map((p) => (
                <option key={p.id} value={p.id}>
                  {directions[p.track]} · {r.category} · {p.version} · {rateText(p)}
                </option>
              ))}
            </select>
          </label>
        )}
      </div>
      {method === 'hourly' && (
        <>
          {departmentRate ? (
            <div className="rule-standard">
              <strong>部门默认价　{rateText(departmentRate)}</strong>
              <span>
                有效期 {departmentRate.from} 至 {departmentRate.until}（不含）
              </span>
            </div>
          ) : (
            <p>请由超级管理员在「费用标准」中发布该方向和类目的课时费。</p>
          )}
          {r.rates.map((v) => (
            <div className="rule-standard" key={v.version}>
              <strong>
                本交付物 · {rateStatus[v.state]}　{rateText(v)}
              </strong>
              <span>
                {v.from} 至 {v.until}（不含）{v.reason && ' · ' + v.reason}
              </span>
            </div>
          ))}
          <p>
            交付物专属价经财务核准后生效。未覆盖的日期优先使用已核准的<a href="/management/lesson-rates">教师通用价</a>，其次使用部门默认价。
          </p>
        </>
      )}
      {method === 'project' && <p>每个交付物按项目计费一次，完成后按匹配的项目费政策登记预算，不能重复登记课时。</p>}
      {!(method === 'hourly' && pending) && (
        <>
          {method === 'hourly' && departmentRate && (
            <div className="rule-inputs">
              <label>
                教师专属单价（{departmentRate.currency} / {departmentRate.minutes} 分钟）
                <input
                  aria-label="教师专属单价"
                  inputMode="decimal"
                  placeholder="留空沿用现行单价"
                  value={hourlyPrice}
                  onChange={(e) => setHourlyPrice(e.target.value)}
                />
              </label>
              <label>
                生效日（含）
                <input type="date" min={departmentRate.from} max={departmentRate.until} value={from} onChange={(e) => setFrom(e.target.value)} />
              </label>
              <label>
                截止日（不含）
                <input type="date" min={from} max={departmentRate.until} value={until} onChange={(e) => setUntil(e.target.value)} />
              </label>
            </div>
          )}
          <div className="rule-inputs">
            {method === 'project' && (
              <label>
                教师项目结算价（元）
                <input inputMode="decimal" value={price} placeholder="独立核定金额" onChange={(e) => set(e.target.value)} />
              </label>
            )}
            <label>
              核价依据
              <input value={approval} maxLength={256} placeholder="审批单号或说明" onChange={(e) => reason(e.target.value)} />
            </label>
            <button
              type="button"
              className="rule-save"
              disabled={
                !approval.trim() ||
                (method === 'project' && !price) ||
                (proposing &&
                  (!departmentRate || !from || !until || from >= until || from < departmentRate.from || until > departmentRate.until))
              }
              onClick={() =>
                void save('deliveryPrice', {
                  ...key,
                  method,
                  approval,
                  price: method === 'project' ? price : hourlyPrice,
                  ...(proposing ? { policyId: selected, validFrom: from, validUntil: until } : {}),
                })
              }
            >
              {proposing ? '提交财务复核' : '保存教师结算'}
            </button>
          </div>
        </>
      )}
      {r.approval && (
        <small>
          结算设置 V{r.revision} · {r.approval}
        </small>
      )}
      {r.price && method === 'project' && r.completed && (
        <div className="rule-inputs">
          <label>
            项目费用发生日
            <input
              type="date"
              value={occurredOn}
              onChange={(e) => {
                day(e.target.value);
                policy('');
              }}
            />
          </label>
          <label>
            项目费政策
            <select aria-label="项目费政策" value={selectedProject} onChange={(e) => policy(e.target.value)}>
              <option value="">{policies.length ? '请选择适用政策' : '该日无有效项目费政策'}</option>
              {policies.map((p) => (
                <option key={p.id} value={p.id}>
                  {categoryName(p.category)} · V{p.version}
                </option>
              ))}
            </select>
          </label>
          <button
            type="button"
            className="rule-save"
            disabled={!selectedProject || price !== r.price || !!approval}
            onClick={() => void save('deliveryBudget', { ...key, occurredOn, policyId: selectedProject })}
          >
            登记预算 {money(r.price, 'CNY')}
          </button>
        </div>
      )}
    </div>
  );
}

function Desk({ request, department, prices }: { request: AdminRequest; department: string; prices: boolean }) {
  const [q, search] = useState('');
  const [offset, page] = useState(0);
  const [track, select] = useState('设计');
  const [busy, setBusy] = useState(false);
  const [error, fail] = useState('');
  const [info, notify] = useState('');
  const query = useQuery({
    queryKey: ['system', 'contract-rules', department, prices, q, offset],
    gcTime: 0,
    staleTime: 0,
    refetchOnWindowFocus: false,
    queryFn: async () => {
      const params = new URLSearchParams({ department, ...(q ? { q } : {}), offset: String(offset) });
      if (prices) return { prices: (await (await request(`admin/deliveryPrices?${params}`)).json()) as Price[] };
      return { templates: (await (await request(`admin/deliveryTemplates?${params}`)).json()) as Template[] };
    },
  });
  const save: Save = async (route, data) => {
    setBusy(true);
    fail('');
    notify('');
    try {
      await request(`admin/${route}`, JSON.stringify({ data: { department, ...data } }));
      notify(
        {
          deliveryTemplate: '已发布新版本，交付类目已同步到费用标准。已签合同保留原约定。',
          deliveryPrice: 'policyId' in data ? '已提交教师专属单价，待财务独立复核。' : '已保存教师结算。',
          deliveryBudget: '已登记项目费预算，尚未付款。',
        }[route],
      );
      await query.refetch();
    } catch (err) {
      fail(err instanceof Error ? err.message : '未能确认操作结果，请刷新后核对。');
    } finally {
      setBusy(false);
    }
  };
  const templates = query.data?.templates;
  const active = templates?.find((t) => t.track === track);
  const rows = query.data?.prices;
  return (
    <>
      {prices && (
        <form
          className="rule-inputs"
          onSubmit={(e) => {
            e.preventDefault();
            search(String(new FormData(e.currentTarget).get('term')).trim());
            page(0);
            notify('');
            fail('');
          }}
        >
          <input type="search" name="term" maxLength={100} placeholder="学生、编号、类目、交付物或老师" aria-label="搜索交付物" />
          <button className="button outline" type="submit" disabled={busy}>
            查询
          </button>
        </form>
      )}
      {query.isPending && <p>正在读取…</p>}
      {(query.isError || error) && (
        <p role="alert">
          {error || query.error?.message}{' '}
          <button
            type="button"
            onClick={() => {
              fail('');
              void query.refetch();
            }}
          >
            刷新核对
          </button>
        </p>
      )}
      {info && <p role="status">{info}</p>}
      <fieldset disabled={busy}>
        {templates && active && (
          <div className="rule-layout">
            <div className="rule-tracks">
              {templates.map((t) => (
                <button
                  type="button"
                  key={t.id}
                  aria-pressed={t.track === track}
                  onClick={() => {
                    select(t.track);
                    fail('');
                    notify('');
                  }}
                >
                  <strong>
                    {t.track} · {t.name}
                  </strong>
                  <span>
                    {money(sumItems(t.terms.items), 'CNY')}　V{t.version}
                  </span>
                </button>
              ))}
            </div>
            <TemplateEditor key={active.id} initial={active} save={save} />
          </div>
        )}
        {rows && (
          <>
            {!rows.length && <p>暂无匹配的交付物。</p>}
            {rows.slice(0, 25).map((r) => (
              <details key={r.id} className="rule-price">
                <summary>
                  <strong>
                    {r.student} · {r.track && directions[r.track] + ' · '}
                    {r.category} · {r.content}
                  </strong>
                  <span>
                    {r.code}　{r.teacher || '待派师'}　{r.completed ? '已完成' : '进行中'}
                  </span>
                  <b>{priceStatus(r)}</b>
                </summary>
                <PriceEditor key={[r.version, r.revision, r.binding, r.budgetId].join('/')} row={r} save={save} />
              </details>
            ))}
            <div className="rule-footer">
              <button type="button" disabled={!offset} onClick={() => page(offset - 25)}>
                上一页
              </button>
              第 {1 + offset / 25} 页
              <button type="button" disabled={rows.length <= 25} onClick={() => page(offset + 25)}>
                下一页
              </button>
            </div>
          </>
        )}
      </fieldset>
    </>
  );
}

export default function ContractRules({
  request,
  prices,
  ruleDepartment,
}: {
  request: AdminRequest;
  prices: boolean;
  ruleDepartment?: { current: string };
}) {
  const [code, choose] = useState(ruleDepartment?.current ?? '');
  const units = useQuery({
    queryKey: ['system', 'rule-units'],
    gcTime: 0,
    staleTime: 0,
    queryFn: async (): Promise<Unit[]> => (await request('admin/units')).json(),
  });
  const department = code || units.data?.[0]?.code;
  return (
    <section className="panel contract-rules">
      <div className="rule-footer">
        <h2>{prices ? '教师结算' : '合同交付规则'}</h2>
        <label>
          适用部门
          <select
            value={department ?? ''}
            onChange={(e) => {
              choose(e.target.value);
              if (ruleDepartment) ruleDepartment.current = e.target.value;
            }}
          >
            {units.data?.map((u) => (
              <option key={u.id} value={u.code}>
                {u.name}
              </option>
            ))}
          </select>
        </label>
      </div>
      <p>
        {prices
          ? '教务派师后，由部门负责人按交付物核价。教师结算独立于客户合同价、赠送金额和退费标准。'
          : '组合服务合并计价，每个交付物可独立派师。切换模板前请先发布需要保留的修改。'}
      </p>
      {units.isError && <p role="alert">{units.error.message}</p>}
      {units.isSuccess && !department && <p>请先配置部门。</p>}
      {department && <Desk key={department + prices} request={request} department={department} prices={prices} />}
    </section>
  );
}
