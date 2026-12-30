import { useWorkspace } from '../../lib/workspace';
import { Empty } from '../../ui/Feedback';
import { PageLink, PageTitle } from '../../ui/Business';
import { BookNav } from '../finance/Presentation';
import { DepartmentBooks } from '../finance/DepartmentBooks';
import NonHourlyRecords from '../teaching/NonHourlyRecords';
import { ImportReviews } from './ImportReviews';
import { ClaimDetail } from './ClaimView';
import { Categories, ClaimCollection, Sources } from './Collections';
import { SettlementDetail, Settlements } from './Settlements';
import { LessonRates } from './LessonRates';
import './payroll.css';

const titles: Record<string,string> = {
  directorRates: '教师单价', teacherStatements: '个人财务中心', teacherStatement: '个人申报详情', financeLessons: '课时核验', categories: '费用类别', reviews: '财务核验', review: '费用核验详情', settlements: '月度结算与账本', settlement: '月结单详情',
};
export default function Screen({screen,id}: {screen:string; id?:string}) {
  const {session} = useWorkspace();
  if (screen === 'directorRates' && session.role === 'director') return <div className="biz-page finance-view payroll" data-screen={screen}>
    <PageTitle title="教师单价">选择本部门老师和课程类别设置单价。财务核准后，按授课日期生效。</PageTitle>
    <LessonRates />
  </div>;
  const teacher = screen==='teacherStatements' || screen==='teacherStatement';
  if (!Object.hasOwn(titles,screen) || session.role !== (teacher ? 'teacher' : 'finance')) return <Empty title="无法访问">当前身份没有此页面的业务权限。</Empty>;
  const settlement = screen==='settlements';
  const lessons = screen==='financeLessons';
  return <div className="biz-page finance-view payroll" data-screen={screen} key={`${screen}:${id ?? ''}`}>
    {screen!=='teacherStatements' && <PageTitle title={titles[screen]!}>{settlement ? null : teacher ? '查看申报、修订与历史财务发放记录。' : lessons ? '核对上课分钟、实际课时和教师单价，核验后进入月度待结算' : `当前部门：${session.departmentName}`}</PageTitle>}
    {!teacher && !lessons && !settlement && (screen==='settlement' ? <BookNav current="settlements"/> : <nav className="biz-tabs" aria-label="财务业务">
      <PageLink to="/finance/lessons">授课与费用来源</PageLink>
      <PageLink to="/finance/categories" current={screen==='categories'}>费用类别</PageLink>
      <PageLink to="/finance/reviews" current={screen==='reviews' || screen==='review'}>财务核验</PageLink>
      <PageLink to="/finance/settlements">月度结算</PageLink>
    </nav>)}
    {screen==='teacherStatements' && <><ClaimCollection teacher title={titles[screen]}/><div id="pay-sources"><Sources teacher/></div></>}
    {(settlement || lessons) && <DepartmentBooks initial={lessons ? 'students' : undefined}/>}
    {lessons && <><NonHourlyRecords/><ImportReviews/><LessonRates/><ClaimCollection teacher={false} lessonsOnly/><Sources teacher={false}/></>}
    {screen==='categories' && <Categories/>}{screen==='reviews' && <ClaimCollection teacher={false}/>}
    {(screen==='teacherStatement' || screen==='review') && id && <ClaimDetail teacher={teacher} id={id}/>}
    {screen==='settlements' && <Settlements/>}{screen==='settlement' && id && <SettlementDetail id={id}/>}
  </div>;
}
