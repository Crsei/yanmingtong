import { PageTitle } from '../../ui/Business';
import { Editorial } from './Editorial';
import { GuestOffers, Entitlements } from './Guest';
import { GuestOrders, OrderResult } from './Orders';
import { PublicCatalogue, PublicHome, PublicItem } from './Public';
import './guest.css';

export default function Publishing({screen,id}:{screen:string;id?:string}) {
  switch (screen) {
    case 'reviews': return <Editorial/>;
    case 'publicHome': return <PublicHome/>;
    case 'guestOrders': return <GuestOrders/>;
    case 'guestOrder': if(id) return <OrderResult key={id} id={id}/>;break;
    case 'publicLectures': case 'publicResources': case 'publicAdmissions': return <PublicCatalogue key={screen} screen={screen}/>;
    case 'publicItem': if(id) return <PublicItem key={id} id={id}/>;break;
    case 'offers': return <GuestOffers/>;
    case 'entitlements': return <Entitlements/>;
  }
  return <div className="biz-page"><PageTitle title="内容页面不可用"/><p role="alert">当前入口或资源编号无效。</p></div>;
}
