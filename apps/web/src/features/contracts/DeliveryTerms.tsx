import { useId, useState } from 'react';
import { money, units } from '../sales/Presentation';
import { amountPattern } from './Collections';
import type { Schema } from './data';
import './delivery-terms.css';

export type Template = Schema['DeliveryTemplate'];
type Terms = Schema['DeliveryTerms'];
type Item = Schema['RuleItem'];
type Task = Schema['RuleTask'];
type Refund = Schema['RefundRules'];

const categories = ['作品集', '论文', '专利', '竞赛', '文书', '面试', '软著', '实习', '绩点辅导', '学习规划', '科研', '申请指导', '英语口语'];
const blankTask = (): Task => ({ category: '', name: '', quantity: 1, unit: '项', acceptance: '' });
export function sumItems(items: Item[]) {
  return items.reduce((sum, item) => sum + (amountPattern.test(item.amount) ? units(item.amount) : 0n), 0n);
}
const taskCount = (items: Item[]) => items.reduce((n, i) => n + i.tasks.length, 0);

export function validateTerms(terms: Terms, signing: boolean) {
  if (!terms.items.length || !sumItems(terms.items)) return '请保留至少一个收费项目。';
  if (taskCount(terms.items) > 100) return '交付物总数不能超过 100 个。';
  for (const [i, item] of terms.items.entries()) {
    if (!item.title.trim() || !amountPattern.test(item.amount) || item.gift !== (units(item.amount) === 0n))
      return '请核对第 ' + (i + 1) + ' 项的名称与价格，免费项目请勾选赠送。';
    if (!item.tasks.length) return item.title + ' 需要至少一个交付物。';
    for (const task of item.tasks) {
      if (
        !task.category.trim() ||
        task.category.trim() !== task.category ||
        !task.name.trim() ||
        !task.acceptance.trim() ||
        !task.unit.trim() ||
        !Number.isInteger(task.quantity) ||
        task.quantity < 1 ||
        task.quantity > 10000
      )
        return '请补齐「' + item.title + '」的类目、服务名称、数量、单位和验收标准。';
      if (signing && !task.deadline) return '请设置「' + task.name + '」的交付日期，或统一填入日期。';
    }
  }
  const r = terms.refund;
  const percent = (v: string) => amountPattern.test(v) && units(v) <= 1000000n;
  if (!r.termination.trim() || !r.outcome.trim() || !terms.paymentTerms.trim()) return '请填写付款约定与退费规则。';
  if (r.hourlyDeduction && !amountPattern.test(r.hourlyDeduction)) return '请核对退费时的课时扣费标准。';
  if ((r.terminationPercent && !percent(r.terminationPercent)) || r.tiers.some((t) => !t.condition.trim() || !percent(t.percent)))
    return '请核对退费条件与比例，比例范围为 0 至 100。';
  return '';
}

function RefundFields({ rules, change }: { rules: Refund; change: (r: Refund) => void }) {
  const patch = (p: Partial<Refund>) => change({ ...rules, ...p });
  return (
    <div className="terms-refund">
      <label>
        中途终止条件与扣费依据
        <textarea rows={3} maxLength={2048} value={rules.termination} onChange={(e) => patch({ termination: e.target.value })} />
      </label>
      <div className="terms-pair">
        <label>
          退费时扣费（元／课时）
          <input
            inputMode="decimal"
            placeholder="不适用则留空"
            value={rules.hourlyDeduction ?? ''}
            onChange={(e) => patch({ hourlyDeduction: e.target.value || undefined })}
          />
        </label>
        <label>
          终止违约金（实付金额 %）
          <input
            inputMode="decimal"
            placeholder="不适用则留空"
            value={rules.terminationPercent ?? ''}
            onChange={(e) => patch({ terminationPercent: e.target.value || undefined })}
          />
        </label>
      </div>
      <label>
        未达标、逾期与退费范围
        <textarea rows={4} maxLength={2048} value={rules.outcome} onChange={(e) => patch({ outcome: e.target.value })} />
      </label>
      <div className="terms-bar">
        <strong>按实付金额分档退费</strong>
        <button
          type="button"
          className="terms-action"
          disabled={rules.tiers.length >= 20}
          onClick={() => patch({ tiers: [...rules.tiers, { condition: '', percent: '' }] })}
        >
          ＋ 添加档位
        </button>
      </div>
      {rules.tiers.map((t, i) => {
        const update = (p: Partial<typeof t>) => patch({ tiers: rules.tiers.map((v, j) => (i === j ? { ...t, ...p } : v)) });
        return (
          <div className="terms-tier" key={i}>
            <label>
              第 {i + 1} 档条件
              <input maxLength={256} value={t.condition} onChange={(e) => update({ condition: e.target.value })} />
            </label>
            <label>
              退费比例（%）
              <input inputMode="decimal" value={t.percent} onChange={(e) => update({ percent: e.target.value })} />
            </label>
            <button
              className="terms-remove"
              type="button"
              aria-label={'删除第' + (i + 1) + '档'}
              onClick={() => patch({ tiers: rules.tiers.filter((_, j) => j !== i) })}
            >
              ×
            </button>
          </div>
        );
      })}
      <p className="terms-hint">退费需核对实际收款、履约证据及适用条款。档位不叠加，保存规则不会发起退款。</p>
    </div>
  );
}

export function TermsEditor({ terms, change, signing = false }: { terms: Terms; change: (next: Terms) => void; signing?: boolean }) {
  const [tab, setTab] = useState<'items' | 'payment' | 'refund'>('items');
  const [active, expand] = useState(terms.items.length === 1 ? 0 : -1);
  const [date, setDate] = useState('');
  const list = useId();
  const { items } = terms;
  const count = taskCount(items);
  const pending = items.flatMap((i) => i.tasks).filter((t) => !t.deadline).length;
  function replace(next: Item[]) {
    change({ ...terms, items: next });
  }
  function fillDates(all: boolean) {
    if (!date) return;
    replace(items.map((i) => ({ ...i, tasks: i.tasks.map((t) => (t.deadline && !all ? t : { ...t, deadline: date })) })));
  }
  return (
    <section className="delivery-terms" aria-label="合同交付规则">
      <div className="terms-summary">
        <span>
          <strong>{items.length}</strong> 个计价项　<span>{count} 个交付物</span>
        </span>
        <span>
          分项合计 <b>{money(sumItems(items), 'CNY')}</b>
        </span>
      </div>
      <div className="terms-nav">
        {(
          [
            ['items', '交付与定价'],
            ['payment', '付款约定'],
            ['refund', '退费规则'],
          ] as const
        ).map(([key, title]) => (
          <button key={key} type="button" aria-pressed={tab === key} onClick={() => setTab(key)}>
            {title}
          </button>
        ))}
      </div>
      {tab === 'payment' && (
        <div className="terms-refund">
          <label>
            付款安排与履约条件
            <textarea
              rows={6}
              value={terms.paymentTerms}
              maxLength={2048}
              onChange={(e) => change({ ...terms, paymentTerms: e.target.value })}
            />
          </label>
          <p className="terms-hint">在分期收款中逐笔核对实际金额和日期。付款条件仅供核对，不自动标记到账。</p>
        </div>
      )}
      {tab === 'refund' && <RefundFields rules={terms.refund} change={(refund) => change({ ...terms, refund })} />}
      {tab === 'items' && (
        <>
          {signing && (
            <div className="terms-date">
              <label>
                统一交付日期
                <input type="date" value={date} onChange={(e) => setDate(e.target.value)} />
              </label>
              <button type="button" className="terms-action" disabled={!date || !pending} onClick={() => fillDates(false)}>
                填入空白日期（{pending}）
              </button>
              {pending < count && (
                <button type="button" className="terms-action" disabled={!date} onClick={() => fillDates(true)}>
                  覆盖全部
                </button>
              )}
            </div>
          )}
          <datalist id={list}>
            {categories.map((c) => (
              <option key={c} value={c} />
            ))}
          </datalist>
          <div className="terms-list">
            {items.map((item, i) => {
              const patch = (p: Partial<Item>) => replace(items.map((v, j) => (i === j ? { ...v, ...p } : v)));
              const tasks = item.tasks;
              const isOpen = i === active;
              return (
                <div className="terms-item" key={i} data-open={isOpen}>
                  <div className="terms-row">
                    <button type="button" className="terms-toggle" aria-expanded={isOpen} onClick={() => expand(isOpen ? -1 : i)}>
                      <span aria-hidden="true">{isOpen ? '▾' : '▸'}</span>
                      <span>
                        {item.title || '新计价项'}
                        <small>
                          {tasks.length} 个交付物{tasks.length > 1 ? ' · 合并计价' : ''}
                        </small>
                      </span>
                    </button>
                    <label className="terms-price">
                      ¥
                      <input
                        aria-label={'第' + (i + 1) + '项合同价'}
                        disabled={item.gift}
                        inputMode="decimal"
                        maxLength={24}
                        value={item.amount}
                        onChange={(e) => patch({ amount: e.target.value.replaceAll(',', '') })}
                      />
                    </label>
                    <label className="terms-gift">
                      <input
                        type="checkbox"
                        aria-label={'第' + (i + 1) + '项赠送'}
                        checked={item.gift}
                        onChange={(e) => patch({ gift: e.target.checked, amount: e.target.checked ? '0' : '' })}
                      />
                      赠送
                    </label>
                  </div>
                  {isOpen && (
                    <div className="terms-body">
                      <label>
                        计价项名称
                        <input value={item.title} maxLength={128} onChange={(e) => patch({ title: e.target.value })} />
                      </label>
                      {tasks.map((task, j) => {
                        const update = (p: Partial<Task>) => patch({ tasks: tasks.map((v, k) => (k === j ? { ...v, ...p } : v)) });
                        return (
                          <div className="terms-task" key={j}>
                            <div className="terms-bar">
                              <strong>交付物 {j + 1}</strong>
                              {tasks.length > 1 && (
                                <button className="terms-remove" type="button" onClick={() => patch({ tasks: tasks.filter((_, k) => j !== k) })}>
                                  移除交付物
                                </button>
                              )}
                            </div>
                            <div className="terms-task-grid">
                              <label>
                                交付类目
                                <input list={list} maxLength={40} value={task.category} onChange={(e) => update({ category: e.target.value })} />
                              </label>
                              <label>
                                具体服务名称
                                <input maxLength={128} value={task.name} onChange={(e) => update({ name: e.target.value })} />
                              </label>
                              <label>
                                数量
                                <input
                                  type="number"
                                  min={1}
                                  max={10000}
                                  value={task.quantity || ''}
                                  onChange={(e) => update({ quantity: Number(e.target.value) })}
                                />
                              </label>
                              <label>
                                单位
                                <input maxLength={16} value={task.unit} onChange={(e) => update({ unit: e.target.value })} />
                              </label>
                            </div>
                            <label>
                              验收标准
                              <textarea
                                rows={2}
                                maxLength={1800}
                                value={task.acceptance}
                                onChange={(e) => update({ acceptance: e.target.value })}
                              />
                            </label>
                            <div className="terms-pair">
                              {signing && (
                                <label>
                                  交付日期
                                  <input
                                    type="date"
                                    value={task.deadline ?? ''}
                                    onChange={(e) => update({ deadline: e.target.value || undefined })}
                                  />
                                </label>
                              )}
                              <label>
                                截止时刻（北京时间，选填）
                                <input type="time" value={task.time ?? ''} onChange={(e) => update({ time: e.target.value || undefined })} />
                              </label>
                            </div>
                          </div>
                        );
                      })}
                      <div className="terms-bar">
                        <button
                          className="terms-action"
                          type="button"
                          disabled={count >= 100}
                          onClick={() => patch({ tasks: [...tasks, blankTask()] })}
                        >
                          ＋ 添加交付物（合并计价）
                        </button>
                        <button
                          className="terms-remove"
                          type="button"
                          disabled={items.length <= 1}
                          onClick={() => {
                            replace(items.filter((_, j) => j !== i));
                            expand(-1);
                          }}
                        >
                          删除计价项
                        </button>
                      </div>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
          <button
            className="terms-add"
            type="button"
            disabled={count >= 100}
            onClick={() => {
              replace([...items, { title: '', amount: '', gift: false, tasks: [blankTask()] }]);
              expand(items.length);
            }}
          >
            ＋ 添加计价项
          </button>
        </>
      )}
    </section>
  );
}

export function SignedTerms({ template }: { template: Template }) {
  const { items, paymentTerms, refund } = template.terms;
  return (
    <section className="signed-terms">
      <h3>合同交付明细</h3>
      <p>
        {template.track} · {template.name}　V{template.version}　{taskCount(items)} 个交付物
      </p>
      {items.map((item, i) => (
        <details key={i}>
          <summary>
            {item.title}
            <b>{item.gift ? '赠送' : money(item.amount, 'CNY')}</b>
          </summary>
          {item.tasks.map((t, j) => (
            <div key={j}>
              <strong>
                {t.category} · {t.name}　{t.quantity} {t.unit}
              </strong>
              <small>
                　{t.deadline} {t.time}
              </small>
              <p>{t.acceptance}</p>
            </div>
          ))}
        </details>
      ))}
      <details>
        <summary>付款约定</summary>
        <p>{paymentTerms}</p>
      </details>
      <details>
        <summary>退费规则</summary>
        <p>
          <strong>中途终止　</strong>
          {refund.termination}
        </p>
        {refund.hourlyDeduction && <p>未完成项扣费 {money(refund.hourlyDeduction, 'CNY')}／课时</p>}
        {refund.terminationPercent && <p>终止违约金按实付金额的 {refund.terminationPercent}%</p>}
        <p>
          <strong>未达标与逾期　</strong>
          {refund.outcome}
        </p>
        {refund.tiers.map((t, i) => (
          <p key={i}>
            {t.condition}　退实付金额的 {t.percent}%
          </p>
        ))}
      </details>
    </section>
  );
}
