import { Dividend, Dividends } from './Dividends';
import { Ledgers } from './Ledgers';
import { Management } from './Management';
import { Obligations } from './Obligations';
import { Intake, Intakes, Receipts } from './Receipts';

export default function Screen({screen,id}:{screen:string;id?:string}) {
  let page;
  switch(screen) {
    case 'intakes': page=<Intakes key={screen}/>; break;
    case 'intake': if(id)page=<Intake key={id} id={id}/>; break;
    case 'receipts': page=id?<Receipts key={id} id={id}/>:<Intakes key={screen} receipts/>; break;
    case 'expenses': page=<Obligations key={screen} kind="expense"/>;break;
    case 'patentFees': page=<Obligations key={screen} kind="patent"/>;break;
    case 'ledgers': page=<Ledgers/>;break;
    case 'dividends': page=<Dividends/>;break;
    case 'dividend': if(id)page=<Dividend key={id} id={id}/>;break;
    case 'operations': case 'quality': case 'personnel': page=<Management key={screen} report={screen}/>;break;
  }
  if(!page)throw new Error('财务页面路径无效。');
  return <div className="biz-page finance-view money-workspace" data-money-screen={screen}>{page}</div>;
}
