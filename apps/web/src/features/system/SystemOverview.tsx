import type { components, Session } from '@yanmingtong/api-client';
import { useEffect, useState } from 'react';
import { dataOrThrow } from '../../lib/api';
import { scopedApi } from '../../lib/session';
import { Failure, Loading } from '../../ui/Feedback';
import styles from './SystemOverview.module.css';

type Overview = components['schemas']['SystemOverview'];
const metrics = [
  ['employees', '在岗员工'], ['leads', '客户线索'], ['students', '学生档案'],
  ['contracts', '签约合同'], ['deliveries', '交付任务'], ['openIssues', '未关闭问题'],
] as const;

export default function SystemOverview({ session }: { session: Session }) {
  const [department, select] = useState('');
  const [view, setView] = useState<Overview>();
  const [error, setError] = useState<unknown>();
  const [revision, refresh] = useState(0);
  useEffect(() => {
    const request = new AbortController();
    const api = scopedApi(session);
    async function load() {
      try {
        const result = dataOrThrow(await api.GET('/system/overview', {
          params: { query: { department: department || undefined } }, signal: request.signal, cache: 'no-store',
        }));
        if (!request.signal.aborted) setView(result);
      } catch (cause) {
        if (!request.signal.aborted) setError(cause);
      }
    }
    void load();
    return () => request.abort();
  }, [session, department, revision]);

  // Keep the selector usable during a switch, but never label old totals with a new department.
  const current = !department || department === view?.department ? view : undefined;
  const retry = () => { setError(undefined); setView(undefined); refresh(n => n + 1); };
  return <section className={styles.overview} aria-label="部门概览">
    <div className={styles.toolbar}>
      {view && <label>查看部门<select value={department || view.department} onChange={event => {
        setError(undefined);
        select(event.target.value);
      }}>
        {view.departments.map(unit => <option key={unit.code} value={unit.code}>{unit.name} · {unit.code}</option>)}
      </select></label>}
      <span>仅查看汇总，不会切换你的登录身份。</span>
      {current && !error && <button type="button" className="button outline" onClick={retry}>刷新数据</button>}
    </div>
    {error != null ? <Failure error={error} retry={retry} /> : !current ? <Loading>正在读取部门数据…</Loading> : <>
      <dl className={styles.metrics}>
        {metrics.map(([field, title]) => <div key={field}><dt>{title}</dt><dd>{current[field].toLocaleString('zh-CN')}</dd></div>)}
      </dl>
      <div className={styles.panel}>
        <h2>合同收款</h2>
        {current.balances.length === 0 ? <p>该部门暂无已签合同。</p> : <div className={styles.scroll}>
          <table><thead><tr><th>币种</th><th>合同应收</th><th>累计实收</th><th>尚未收款</th></tr></thead>
            <tbody>{current.balances.map(row => <tr key={row.currency}>
              <th scope="row">{row.currency}</th><td>{row.receivable}</td><td>{row.received}</td><td>{row.outstanding}</td>
            </tr>)}</tbody>
          </table>
        </div>}
      </div>
      <div className={styles.panel}>
        <h2>教务统计规则</h2>
        <p>{current.academicPolicy ? '已发布。可在「业务规则」中查看版本和统计口径。' : '尚未发布。请在「业务规则」选择该部门并发布已批准的教务统计规则，再查看服务质量。'}</p>
      </div>
    </>}
  </section>;
}
