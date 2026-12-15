import { Roster, Followups } from './Advising';
import { Library, Messages } from './Library';
import { Lessons } from './Lessons';
import { Task, Tasks } from './Tasks';
import './teaching.css';

export default function Screen({ screen, id }: { screen: string; id?: string }) {
  let page;
  switch (screen) {
    case 'roster': page = <Roster />; break;
    case 'followups': page = id && <Followups key={id} id={id} />; break;
    case 'advisorLibrary': page = <Library advising />; break;
    case 'advisorMessages': page = <Messages />; break;
    case 'tasks': page = <Tasks />; break;
    case 'task': page = id && <Task key={id} id={id} />; break;
    case 'lessons': page = <Lessons />; break;
    case 'teacherLibrary': page = <Library advising={false} />; break;
    default: throw new Error('未知教学页面');
  }
  return <div className="biz-page teaching-page">{page ?? <p role="alert">未指定记录编号。</p>}</div>;
}
