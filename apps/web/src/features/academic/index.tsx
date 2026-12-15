import { DeliveryDetail } from './Delivery';
import { Intake, Student, Students } from './Students';
import { Deliveries, Risks } from './Reports';
import { Ticket, Tickets } from './Tickets';
import { Library } from './Library';
import './reports.css';

export default function Screen({screen,id}:{screen:string;id?:string}) {
  const content = screen === 'students' ? <Students/> : screen === 'intake' && id ? <Intake id={id}/> : screen === 'student' && id ? <Student id={id}/> : screen === 'deliveries' ? <Deliveries/> : screen === 'delivery' && id ? <DeliveryDetail id={id}/> : screen === 'overview' ? <Deliveries overview/> : screen === 'risks' ? <Risks/> : screen === 'tickets' ? <Tickets/> : screen === 'ticket' && id ? <Ticket id={id}/> : screen === 'library' ? <Library/> : <p role="alert">找不到此教务页面。</p>;
  return <div className="biz-page academic-page" key={`${screen}/${id ?? ''}`}>{content}</div>;
}
