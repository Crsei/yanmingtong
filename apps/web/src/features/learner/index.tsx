import { PageTitle, QueryState } from '../../ui/Business';
import { Applications } from './Applications';
import { Catalogue } from './Catalogue';
import { Feed, Home, Profile, Tasks, TeachingResources } from './Learning';
import { Materials } from './Materials';
import { useDashboard } from './shared';
import './learner.css';

const titles = {
  dashboard: '我的工作台', profile: '我的学籍', tasks: '信息及任务', materials: '我的个人材料',
  feed: '消息通知', applications: '我的投递与去向', resources: '资料库',
};
const descriptions: Record<string, string> = {
  tasks: '查看服务信息、交付任务和老师记录的学习进度。',
  feed: '查收教务、学管和老师发来的消息及附件。',
  resources: '查看向你开放的讲座、技能课和文本资料。',
};
type PersonalScreen = 'dashboard' | 'profile' | 'tasks' | 'materials' | 'feed';
function Personal({ screen }: { screen: PersonalScreen }) {
  const dashboard = useDashboard();
  return <QueryState query={dashboard}>{data => {
    switch (screen) {
      case 'dashboard': return <Home data={data} />;
      case 'profile': return <Profile profile={data.profile} />;
      case 'tasks': return <Tasks data={data} />;
      case 'materials': return <Materials data={data} />;
      case 'feed': return <Feed messages={data.messages} />;
    }
  }}</QueryState>;
}
export default function Screen({ screen }: { screen: string; id?: string }) {
  let body;
  switch (screen) {
    case 'dashboard': case 'profile': case 'tasks': case 'materials': case 'feed': body = <Personal screen={screen} />; break;
    case 'resources': body = <TeachingResources />; break;
    case 'admissions': return <section className="biz-page learner-page"><Catalogue /></section>;
    case 'applications': body = <Applications />; break;
    default: throw new Error('无对应学生页面');
  }
  return <section className="biz-page learner-page">
    {screen === 'dashboard' ? <h1 className="sr-only">我的工作台</h1> :
      <PageTitle title={titles[screen]}>{descriptions[screen]}</PageTitle>}
    {body}
  </section>;
}
