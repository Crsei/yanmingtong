import { useState } from 'react';
import type { components } from '@yanmingtong/api-client';
import { dataOrThrow } from '../../lib/api';
import { PageLink, Panel, QueryState } from '../../ui/Business';
import { Empty } from '../../ui/Feedback';
import { Grid, useMoneyQuery } from '../finance/shared';
import { Field } from './ClaimView';
import { categoryName } from './data';
import './lesson-categories.css';

type Catalogue = components['schemas']['B4LessonCategories'];
const trackNames = { design: '设计', engineering: '理工', management: '经管' };

function History({ tracks, policies }: Catalogue) {
  const [track, setTrack] = useState('');
  const [category, setCategory] = useState('');
  const [day, setDay] = useState('');
  const selected = tracks.find(t => t.track === track);
  const choices = selected?.categories ?? Array.from(new Set(tracks.flatMap(t => t.categories)));
  const rows = policies.filter(p => (!track || p.track === track) && (!category || p.category === category)
    && (!day || (p.validFrom <= day && day < p.validUntil)));
  return <div className="lesson-catalogue">
    <div className="pay-filters" role="group" aria-label="部门授课政策筛选">
      <Field label="课时方向"><select value={track} onChange={e=>{ setTrack(e.target.value); setCategory(''); }}>
        <option value="">全部</option>{tracks.map(t=><option key={t.track} value={t.track}>{trackNames[t.track]}</option>)}
      </select></Field>
      <Field label="授课类别"><select value={category} onChange={e=>setCategory(e.target.value)}>
        <option value="">全部</option>{choices.map(c=><option key={c} value={c}>{categoryName(c)}</option>)}
      </select></Field>
      <Field label="授课日期"><input type="date" value={day} onChange={e=>setDay(e.target.value)}/></Field>
      {(track || category || day) && <button className="text-action" type="button" onClick={()=>{ setTrack(''); setCategory(''); setDay(''); }}>查看全部版本</button>}
    </div>
    <div className="page-heading">
      <h3>{day ? `${day} 适用的部门政策` : '已发布政策 · 版本记录'}</h3>
      <span className="biz-note" role="status">共 {rows.length} 版</span>
    </div>
    {rows.length ? <Grid heads={['授课类别 / 方向', '政策版本', '每课时单价', '生效日（含）', '失效日（不含）', '计价与付款', '审批依据']}>
      {rows.map(p=><tr key={p.id}>
        <th scope="row">{categoryName(p.category)}<small className="money-note">{trackNames[p.track]}</small></th>
        <td className="money-copy">{p.version}</td>
        <td><strong>{p.rate} {p.currency}</strong><small className="money-note">每 {p.minutesPerUnit} 分钟</small></td>
        <td>{p.validFrom}</td><td>{p.validUntil}</td>
        <td>{p.rounding === 'half_up' ? '四舍五入' : '向下截断'} · {p.digits} 位小数<small className="money-note">{p.allowPartial ? '允许部分付款' : '须全额付款'} · {p.allowCrossMonth ? '可跨月' : '不可跨月'}</small></td>
        <td className="money-copy">{p.approvalRef}</td>
      </tr>)}
    </Grid> : policies.length ? <Empty title="没有匹配的政策">请核对方向、授课类别及业务日期。未核价的授课仍可登记，暂不能申报。</Empty>
      : <Empty title="本部门尚未发布课时费政策">请由管理员依批准件配置类别、单价和有效期。未核价的授课仍可登记，暂不能申报。</Empty>}
    <h3>授课类别许可范围</h3>
    <p className="biz-note">许可范围不代表已经核价。方向以批准件为准，不按部门名称推断。选择类别可核对相应版本。</p>
    <dl className="pay-facts">{tracks.map(t=><div className="lesson-track" key={t.track}>
      <dt>{trackNames[t.track]}方向</dt>
      <dd>{t.categories.map(c=><button type="button" key={c} aria-pressed={track===t.track && category===c}
        aria-label={`查看${trackNames[t.track]}方向${categoryName(c)}政策`} onClick={()=>{ setTrack(t.track); setCategory(c); }}>{categoryName(c)}</button>)}</dd>
    </div>)}</dl>
  </div>;
}

export function LessonCategories() {
  const query = useMoneyQuery(['lesson-categories'], async (api, signal) => dataOrThrow(await api.GET('/finance/lesson-categories', { signal })));
  return <Panel title="授课类别配置" actions={<PageLink to="/finance/lessons">教师个人核价与课时核验</PageLink>}>
    <p className="biz-note">按授课日期计价，优先采用已核准的教师个人单价，否则须匹配唯一的部门政策。已生成的申报保留原计价依据。</p>
    <QueryState query={query}>{data=><History {...data}/>}</QueryState>
    <p className="biz-note">财务仅可查阅部门政策。新增类别或调整单价，请由超级管理员在「系统管理 → 业务规则 → 发布费用标准」选择课时费，依据批准件发布新版本。</p>
  </Panel>;
}
