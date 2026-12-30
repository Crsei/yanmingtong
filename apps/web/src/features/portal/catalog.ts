import type { Session } from '@yanmingtong/api-client';

export type Role = Session['role'];
export type Area = 'contracts' | 'blogger' | 'academic' | 'teaching' | 'cases' | 'payroll' | 'finance' | 'dossier' | 'learner' | 'publishing';
export interface PortalPage { path: string; title: string; area: Area; screen: string; roles: readonly Role[]; anonymous: boolean; navigation: boolean }
const all: readonly Role[] = ['academic','advisor','teacher','finance','director','sales','blogger','student','editor','guest'];
const records: readonly Role[] = ['sales','director','academic','advisor','finance'];
const money: readonly Role[] = ['finance','director'];
const delivery: readonly Role[] = ['academic','teacher'];
const tickets: readonly Role[] = ['academic','advisor','teacher','director'];
function group(area: Area, roles: readonly Role[], rows: ReadonlyArray<readonly [string,string,string]>, anonymous = false): PortalPage[] {
  return rows.map(([path,screen,title]) => ({ path, area, screen, title, roles, anonymous, navigation: !path.includes('$id') }));
}
// Resource IDs distinguish leads, handoffs, students, and deliveries. Do not substitute a student ID for its intake or contract ID.
export const pages: readonly PortalPage[] = [
  ...group('contracts',['sales'],[
    ['/sales/contracts','contracts','签单管理'], ['/sales/contracts/$id','contracts','签单与初始服务'],
    ['/sales/commissions','commissions','销售中介费'], ['/sales/commissions/$id','commissions','学生中介费明细'],
  ]),
  ...group('blogger',['blogger'],[['/blogger/promotions','promotions','宣发记录'],['/blogger/leads','leads','博主获客']]),
  ...group('academic',['academic'],[
    ['/academic/students','students','新生与学生'], ['/academic/intakes/$id','intake','教务接单'], ['/academic/students/$id','student','学生服务计划'],
    ['/academic/deliveries','deliveries','交付与分配'], ['/academic/deliveries/$id','delivery','交付详情'], ['/academic/overview','overview','跟进总览'],
    ['/academic/risks','risks','跟进监管与风险'], ['/academic/library','library','资料开放管理'],
  ]),
  ...group('academic',tickets,[['/tickets','tickets','协同工单'],['/tickets/$id','ticket','工单详情']]),
  ...group('teaching',['advisor'],[
    ['/advising/students','roster','专业学生'], ['/advising/students/$id/followups','followups','学生周跟进'], ['/advising/resources','advisorLibrary','开放资料'], ['/advising/messages','advisorMessages','通知与转发'],
  ]),
  ...group('teaching',['teacher'],[
    ['/teaching/tasks','tasks','我的授课任务'], ['/teaching/tasks/$id','task','任务详情'], ['/teaching/lessons','lessons','授课记录'], ['/teaching/resources','teacherLibrary','开放课件'],
  ]),
  ...group('payroll',['teacher'],[['/teaching/settlements','teacherStatements','个人财务中心'],['/teaching/settlements/$id','teacherStatement','个人结算详情']]),
  ...group('cases',delivery,[['/competitions','competitions','竞赛交付'],['/competitions/$id','competition','竞赛详情'],['/patents','patents','专利交付'],['/patents/$id','patent','专利详情']]),
  ...group('payroll',['director'],[['/management/lesson-rates','directorRates','教师单价']]),
  ...group('payroll',['finance'],[
    ['/finance/lessons','financeLessons','授课核对'], ['/finance/categories','categories','费用类别'], ['/finance/reviews','reviews','费用核验'], ['/finance/reviews/$id','review','核验详情'],
    ['/finance/settlements','settlements','月度结算'], ['/finance/settlements/$id','settlement','结算与发放'],
  ]),
  ...group('finance',['finance'],[
    ['/finance/contract-intakes','intakes','待收合同'], ['/finance/contract-intakes/$id','intake','收款交接详情'], ['/finance/receipts','receipts','合同收款'], ['/finance/receipts/$id','receipts','合同实收'],
    ['/finance/ledgers','ledgers','财务账本'], ['/finance/patent-fees','patentFees','专利代理费'],
  ]),
  ...group('finance',money,[['/finance/expenses','expenses','其他支出']]),
  // Named grants are independent of the active role. Never load or infer them from a dashboard.
  ...group('finance',all,[['/finance/dividends','dividends','分红（需具名授权）'],['/finance/dividends/$id','dividend','专项分红详情']]),
  ...group('finance',money,[['/management/operations','operations','部门经营'],['/management/quality','quality','服务质量'],['/management/personnel','personnel','部门劳务']]),
  ...group('dossier',records,[['/students','directory','学生档案'],['/students/$id/360','dossier','学生 360 档案']]),
  ...group('learner',['student'],[
    ['/student','dashboard','学生首页'], ['/student/me','profile','我的学籍'], ['/student/tasks','tasks','我的任务'], ['/student/materials','materials','我的材料'],
    ['/student/resources','resources','学习资料'], ['/student/feed','feed','业务消息'], ['/student/admissions','admissions','招生资讯与讲座'], ['/student/applications','applications','我的升学申请'],
  ]),
  ...group('publishing',['editor'],[['/content/reviews','reviews','内部资讯审核']]),
  ...group('publishing',[],[['/public','publicHome','公开首页'],['/public/lectures','publicLectures','公开讲座'],['/public/resources','publicResources','公开资料'],['/public/admissions','publicAdmissions','招生资讯预览'],['/public/items/$id','publicItem','公开预览']],true),
  ...group('publishing',['guest'],[['/guest/offers','offers','可购权益'],['/guest/orders','guestOrders','我的订单'],['/guest/orders/$id','guestOrder','支付结果'],['/guest/entitlements','entitlements','我的权益']]),
];
export function menuFor(role: Role, dividendAccess: boolean) {
  return pages.filter(p => p.navigation && (p.screen !== 'dividends' || dividendAccess) && (p.roles.includes(role) || (role === 'guest' && p.anonymous)));
}
