const schedule=['周一','周二','周三','周四','周五','周六','周日'];
const kinds={lesson:'课时费',frontend:'签约费用',fixed:'固定劳务',extra:'额外工作',project:'项目费',labor:'其他劳务',patent:'专利代理',expense:'其他支出',correction:'冲补差'};
const lessonKinds={portfolio:'作品集',design_software:'设计软件课',gpa:'绩点课',paper:'论文',competition:'竞赛',patent:'专利',other:'其他'};
const fees={intermediary:'中介',blogger:'博主',consulting:'咨询',channel:'渠道',sales:'销售',operations:'运营'};
const tracks={design:'设计',engineering:'理工',humanities:'文科'};
const origins={sales:'销售自建',blogger:'博主转介'};
const groups={personnel:'人员',blogger:'博主',consulting:'销售咨询',operations:'运营'};
const payees={seller:'本单销售',blogger:'转介博主',explicit:'指定人员'};
const bases={contract_amount:'实签金额',referral_unit_price:'转介单价',fixed_amount:'固定金额'};
const rounding={half_up:'四舍五入',down:'向下截断'};
const yesNo=v=>v?'是':'否';
const options=values=>Object.fromEntries(values.map(v=>[v,v]));
const digits={type:'number',min:0,max:4,value:2};
const currency={maxLength:3,pattern:'[A-Z]{3}',value:'CNY'};
const show=(input,on)=>{input.parentElement.hidden=input.disabled=!on;};

export function ruleDesk({content,dept,policies,scoped,node,button,edit,field,detail,box,line,facts,tag,time,read,canManage}) {
  const {academic,fees:commissions,finance,lessonTracks,deliveryCategories=[]}=policies;
  const labelFor=key=>deliveryCategories.find(c=>c.category===key)?.label ??
    (key.startsWith('delivery:')?key.slice(9):lessonKinds[key]||fees[key]||key);
  function group(title, rows, add, render, intro) {
    const header=box('title',line(node('h2',title),tag(`${rows.length} 版`)));
    if(add) {
      const actions=line(button('发布'+title,()=>add()));
      if(title==='费用标准')actions.prepend(button('批量设置课时费',batchLessons));
      header.append(actions);
    }
    const pane=box('admin-unit',header);
    if (intro) pane.append(intro);
    if (!rows.length) pane.append(node('p','本部门尚未发布此类规则。'));
    rows.forEach((row,i)=>pane.append(render(row,i))); content.append(pane);
  }
  // Sales can hand off a delivery as 待交付 before this department's first publication.
  const current=academic[0];
  const educationSettings=current??{
    timezone:'Asia/Shanghai',week_start_iso:1,near_days:3,overdue_on_ddl:true,
    open_statuses:['待开始','进行中','待验收','需修改',...(policies.hasPendingDelivery?['待交付']:[])],
    completed_statuses:['已验收','已完成'],denominator:'all',due_service_statuses:[],zero_sample:'null',
  };
  const educationAction=current?'修改教务统计':'发布教务统计';
  function education() {
    const p=educationSettings;
    edit(educationAction,`${dept} · ${current?'已带入本部门当前设置':'已填入默认设置'}，确认提交后生效。交付状态用分号分隔，每个状态只能放在一组。`,'policy',grid=>{
      const add=(name,attrs={})=>field(grid,name,name,attrs);
      add('部门时区',{value:p.timezone});
      add('每周首日',{choices:options(schedule),value:schedule[p.week_start_iso-1]});
      add('临期自然日',{type:'number',min:0,value:p.near_days});
      add('到期当日算逾期',{choices:options(['否','是']),value:yesNo(p.overdue_on_ddl)});
      add('进行中状态集',{value:p.open_statuses.join('；'),placeholder:'多个状态以分号分隔'});
      add('已完成状态集',{value:p.completed_statuses.join('；')});
      const range=add('应跟进范围',{choices:options(['全部学生','按服务状态']),value:p.denominator==='service_status'?'按服务状态':'全部学生'});
      add('零样本显示',{choices:options(['显示为空','显示为零']),value:p.zero_sample==='zero'?'显示为零':'显示为空'});
      const due=add('应跟进服务状态',{value:p.due_service_statuses.join('；')});
      range.onchange=()=>show(due,range.value==='按服务状态');range.onchange();
      return fields=>({department:dept,sheet:'统计规则',expectedVersion:current?.version??0,fields});
    });
  }
  const today=policies.businessDate;
  function nextYear(day) {
    const date=new Date(day+'T00:00:00Z');
    date.setUTCFullYear(date.getUTCFullYear()+1);
    return date.toISOString().slice(0,10);
  }
  const startFor=previous=>previous?.valid_from>today?previous.valid_from:today;
  const newVersion=prefix=>prefix+'-'+today.replaceAll('-','')+'-'+crypto.getRandomValues(new Uint32Array(1))[0].toString(36).toUpperCase();
  const defaultTrack=policies.defaultTrack || 'design';
  const priceAttrs={inputMode:'decimal',pattern:'[0-9]{1,18}(\\.[0-9]{1,8})?'};
  const lessonOptions=track=>{
    const list=new Map(deliveryCategories.filter(c=>c.track===track).map(c=>[c.category,c.label]));
    for(const key of lessonTracks.find(t=>t.track===track)?.categories??[]) {
      if(!list.has(key))list.set(key,lessonKinds[key]);
    }
    return list;
  };
  const sampleRates={design:{portfolio:'150',paper:'200',competition:'150'},humanities:{paper:'200','delivery:英语口语':'120'}};
  function terms(grid,previous) {
    const add=(name,attrs)=>field(grid,name,name,attrs);
    const start=startFor(previous);
    const from=add('生效日',{type:'date',value:start,min:previous?.valid_from??''});
    const until=add('失效日',{type:'date',value:previous?.valid_until>start?previous.valid_until:nextYear(start)});
    let follow=!previous || previous.valid_until<=start;
    until.oninput=()=>{follow=false;};
    from.onchange=()=>{if(follow && from.value)until.value=nextYear(from.value);};
    const money=add('币种',{...currency,value:previous?.currency??'CNY',readOnly:!!previous});
    add('小数位',{...digits,value:previous?.digits??2});
    add('舍入',{choices:options(Object.values(rounding)),value:rounding[previous?.rounding]??'四舍五入'});
    add('允许部分付款',{choices:options(['是','否']),value:yesNo(previous?.allow_partial??true)});
    add('允许跨月',{choices:options(['是','否']),value:yesNo(previous?.allow_cross_month??true)});
    return {from,money};
  }
  function expense(previous) {
    edit(previous?'修改费用标准':'发布费用标准',dept+' · 包含生效日，不含失效日。'+
      (previous?'新标准从所选日期接替原标准，已申报费用保留原记录。':'已预填一年有效期和常用结算选项，可按实际情况修改。'),
      'policy',grid=>{
      grid.classList.add('fee-single');
      const add=(name,attrs={})=>field(grid,name,name,attrs);
      add('版本编号',{maxLength:96,value:newVersion('FY')});
      const kind=add('费用类型',{choices:options(Object.values(kinds)),value:kinds[previous?.kind]??'课时费'});
      const track=add('课时方向',{choices:{'':'按批准件选择',...tracks},value:previous?.track||defaultTrack});
      const category=add('业务类别',{value:previous?.category??'',readOnly:!!previous});
      const select=add('业务类别',{choices:{}});
      const minutes=add('标准分钟',{type:'number',min:1,max:2147483647,value:previous?.minutes_per_unit??60});
      const amount=add('每课时单价',{...priceAttrs,placeholder:'填写部门默认单价'});
      const approval=add('审批依据',{maxLength:256,placeholder:'填写本次实际审批依据'});
      const hint=node('p','','fee-hint');
      grid.before(hint);
      function suggestPrice() {
        const sample=sampleRates[track.value]?.[select.value];
        amount.value=previous?.rate??sample??'';
        hint.textContent=previous?'已带入原标准的课时单价，修改时请核对本次审批依据。':
          (sample?'单价为示例，请按批准金额修改后再提交。':'请按批准金额填写部门默认单价。')+' 个人单价由负责人另行核定。';
      }
      function categories() {
        const project=kind.value==='项目费';
        const linked=new Map(deliveryCategories.filter(c=>project||c.track===track.value).map(c=>[c.category,c.label]));
        select.replaceChildren();
        const group=(title,entries)=>{
          if(!entries.length)return;
          const g=node('optgroup');g.label=title;
          for(const [key,label] of entries)g.append(new Option(label,key));
          select.append(g);
        };
        group('合同交付类目',Array.from(linked));
        if(!project)group('其他授课类别',Array.from(lessonOptions(track.value)).filter(([key])=>!linked.has(key)));
        if(previous) {
          if(!Array.from(select.options).some(o=>o.value===previous.category))select.add(new Option(labelFor(previous.category),previous.category));
          select.value=previous.category;
        } else if(!project && track.value==='design')select.value='portfolio';
        else if(!project)select.value='paper';
        else if(project && linked.has('patent'))select.value='patent';
        if(project) hint.textContent='项目费只设置交付类目的结算方式。派师后由负责人填写项目结算金额。';
        else suggestPrice();
      }
      select.onchange=()=>{if(kind.value==='课时费')suggestPrice();};
      track.onchange=categories;
      kind.onchange=()=>{
        const lesson=kind.value==='课时费', project=kind.value==='项目费', known=lesson||project||kind.value==='签约费用';
        for (const input of [track,minutes,amount,approval]) show(input,lesson);
        show(category,!known); show(select,known);
        hint.textContent='';
        if (lesson||project)categories();
        else if(known) {
          select.replaceChildren(...Object.values(fees).map(v=>new Option(v,v)));
          select.value=fees[previous?.category]??'销售';
          hint.textContent='签约计费已生成对应费用标准。这里仅调整结算规则，无需重复填写提成比例。';
        }
        if(previous) {kind.disabled=true;track.disabled=true;select.disabled=true;}
      };
      kind.onchange();
      terms(grid,previous);
      return fields=>{
        if(previous) {
          fields.费用类型=kinds[previous.kind];
          fields.业务类别=previous.kind==='frontend'?fees[previous.category]:previous.category;
          if(previous.kind==='lesson')fields.课时方向=previous.track;
        }
        if(fields.费用类型==='课时费')fields.课时方向=tracks[fields.课时方向];
        return {department:dept,sheet:'费用标准',fields,replacesId:previous?.id};
      };
    });
  }

  function batchLessons() {
    edit('批量设置课时费',dept+' · 只保存勾选行，按生效日切换。请核对示例价。按项目交付的专利初稿不使用课时费。','policy',(grid,body)=>{
      grid.classList.add('fee-terms');
      const {from,money}=terms(grid);
      field(grid,'审批依据','审批依据',{maxLength:256,placeholder:'本批课时费的审批依据'});
      const tools=box('admin-line fee-tools');
      const direction=field(tools,'课时方向','',{choices:{'':'全部方向',...tracks},value:policies.defaultTrack??'',optional:true});
      const common=field(tools,'统一单价','',{...priceAttrs,placeholder:'可逐行设置',optional:true});
      const count=node('strong');
      const table=node('table',undefined,'fee-table');
      const header=table.createTHead().insertRow();
      for(const text of ['选择','方向','交付 / 授课类别','标准分钟','每课时单价','原标准 / 说明'])header.append(node('th',text));
      const list=table.createTBody();
      const rows=[];
      for(const [track,label] of Object.entries(tracks)) {
        for(const [category,title] of lessonOptions(track)) {
          const row=list.insertRow();
          const control=(type,caption,attrs={})=>{
            const input=node('input');
            Object.assign(input,{type,...attrs});
            input.setAttribute('aria-label',caption+' · '+label+' · '+title);
            row.insertCell().append(input);
            return input;
          };
          const selected=control('checkbox','选择');
          row.insertCell().textContent=label;
          row.insertCell().textContent=title;
          const minutes=control('number','标准分钟',{min:1,max:2147483647});
          const price=control('text','每课时单价',{...priceAttrs,placeholder:'输入单价'});
          const source=row.insertCell();
          const item={row,track,category,selected,minutes,price,source};
          rows.push(item);
          selected.onchange=refresh;
          for (const input of [price,minutes]) input.oninput=()=>{selected.checked=true;item.edited=true;refresh();};
          for (const input of [price,minutes]) input.oninvalid=()=>{if(row.hidden){direction.value='';refresh();}};
        }
      }
      const selectedRows=()=>rows.filter(r=>r.selected.checked);
      function refresh() {
        for(const r of rows) {
          r.row.hidden=!!direction.value && direction.value!==r.track;
          r.row.dataset.selected=String(r.selected.checked);
          r.minutes.required=r.price.required=r.selected.checked;
          if(!r.previous)r.source.textContent=!r.price.value?'未设置':r.edited?'本次填写':'示例价';
        }
        const hidden=selectedRows().filter(r=>r.row.hidden).length;
        count.textContent='已选 '+selectedRows().length+' 项'+(hidden?'（含其他方向 '+hidden+' 项）':'');
      }
      function defaults() {
        for(const r of rows) {
          const p=finance.find(f=>f.kind==='lesson'&&!f.replaced&&f.track===r.track&&f.category===r.category&&
            f.valid_from<=from.value&&from.value<f.valid_until);
          r.previous=p;
          const sample=sampleRates[r.track]?.[r.category];
          if(!r.edited) {
            r.minutes.value=p?.minutes_per_unit??60;
            r.price.value=p?.rate??sample??'';
          }
          if(p)r.source.textContent=p.rate+' '+p.currency+' / '+p.minutes_per_unit+' 分钟';
        }
        refresh();
      }
      direction.onchange=refresh;
      from.addEventListener('change',defaults);
      defaults();
      tools.append(button('全选当前方向',()=>{for(const r of rows)if(!r.row.hidden)r.selected.checked=true;refresh();}),
        button('清空选择',()=>{for(const r of rows)r.selected.checked=false;refresh();}),
        button('应用到已选',()=>{
          if(!common.value || !common.reportValidity()) {common.focus();return;}
          for(const r of selectedRows()){r.price.value=common.value;r.edited=true;}
          refresh();
        }),count);
      const scroll=box('scroll fee-scroll',table);
      body.append(tools,scroll);
      return fields=>{
        if(!selectedRows().length)throw Error('请选择要设置的课时费类别。');
        const lessons=selectedRows().map(r=>{
          if(r.previous && r.previous.currency!==money.value)throw Error('修改现行标准需沿用原币种，请分批设置。');
          return {track:tracks[r.track],category:r.category,minutes:r.minutes.value,rate:r.price.value.trim(),replacesId:r.previous?.id};
        });
        return {department:dept,sheet:'费用标准',fields:{...fields,费用类型:'课时费'},lessons};
      };
    });
  }

  function commission(previous) {
    const from=previous?.effective_from>today?previous.effective_from:today;
    const editing=!!previous;
    edit(editing?'修改签约计费':'发布签约计费',dept+' · 按合同签署日期计算，不重算已签合同。失效日不含当天，留空表示长期有效。','commission',(grid,body)=>{
      grid.classList.add('commission-terms');
      const origin=field(grid,'来源类型','origin',{choices:origins,value:previous?.origin??'sales',disabled:editing});
      const mode=field(grid,'计费方式','mode',{choices:{charge:'按明细计提',waive:'不计提成'},value:previous?.no_commission?'waive':'charge'});
      field(grid,'版本编号','version',{maxLength:96,value:newVersion('QY')});
      field(grid,'生效日','effectiveFrom',{type:'date',value:from,min:previous?.effective_from??''});
      field(grid,'失效日（可选）','effectiveUntil',{type:'date',optional:true,value:previous?.effective_until>from?previous.effective_until:''});
      field(grid,'币种','currency',{...currency,value:previous?.currency??'CNY',readOnly:editing});
      field(grid,'小数位','precision',{...digits,value:previous?.precision_digits??2});
      field(grid,'舍入','rounding',{choices:rounding,value:previous?.rounding??'half_up'});
      const lines=node('fieldset',undefined,'admin-lines fee-lines');
      const hint=node('p','','fee-hint');
      const add=button('添加计费明细',()=>addLine());
      body.append(hint,lines,add);
      let serial=0;
      function addLine(previousLine) {
        const data=previousLine??{};
        const pane=box('admin-binding'), row=box('columns');
        const remove=button('删除本条',()=>{pane.remove();add.disabled=false;});
        pane.append(box('title',node('b','计费明细'),remove),row);lines.append(pane);
        const key=data.key??'fee_'+(++serial)+'_'+crypto.getRandomValues(new Uint32Array(1))[0].toString(36);
        field(row,'明细编号','key',{maxLength:64,value:key});
        field(row,'费用类别','category',{choices:fees,value:data.category??'sales'});
        field(row,'报表分组','group',{choices:groups,value:data.group??'personnel'});
        const blogger=origin.value==='blogger';
        const payee=field(row,'受益人','payee',{choices:blogger?payees:{seller:payees.seller,explicit:payees.explicit},value:data.payee??'seller'});
        const lookup=field(row,'查询本部门人员','lookup',{type:'search',optional:true,placeholder:'输入姓名或工号'});
        const matches=field(row,'指定人员','payeeId',{choices:data.payeeId?{[data.payeeId]:'已选人员 · '+data.payeeId}:{'':'请先查询人员'}});
        let seq=0;
        const search=button('查询人员',async()=>{
          const current=++seq;
          matches.replaceChildren(new Option('读取中…',''));
          try {
            const rows=await read('people',{department:dept,q:lookup.value.trim()});
            if (current!==seq) return;
            const choices=rows.filter(x=>!x.disabled && canManage(x) && x.bindings.some(b=>b.department===dept && b.state==='current'));
            matches.replaceChildren(new Option(!choices.length?'未找到有效人员':rows.length>30?'仅显示前 30 项，请缩小范围':'请选择人员',''),
              ...choices.slice(0,30).map(x=>new Option(x.name+' · '+x.identifiers[0],x.id)));
          } catch(error) { if (current===seq) matches.replaceChildren(new Option(error.message,'')); }
        });
        lookup.oninput=()=>{seq++;matches.replaceChildren(new Option('请重新查询人员',''));};
        lookup.parentElement.append(search);
        payee.onchange=()=>{for (const input of [lookup,matches]) show(input,payee.value==='explicit');};payee.onchange();
        const basis=field(row,'计算基数','basis',{choices:blogger?bases:{contract_amount:bases.contract_amount,fixed_amount:bases.fixed_amount},value:data.basis??'contract_amount'});
        const amount=field(row,'固定金额','amount',{inputMode:'decimal',value:data.amount??'',placeholder:'填写实际金额'});
        const rate=field(row,'比例','rate',{inputMode:'decimal',value:data.rate??'',placeholder:'例如 0.025 代表 2.5%'});
        basis.onchange=()=>{show(amount,basis.value==='fixed_amount');show(rate,amount.disabled);};basis.onchange();
        add.disabled=lines.childElementCount>=64;
      }
      function toggle() {
        const waived=mode.value==='waive';
        lines.hidden=lines.disabled=add.hidden=waived;
        hint.textContent=waived?'适用该规则的合同可正常签单，不生成任何提成，也不新增签约费用标准。':
          (previous?.lines.length?'已带入原计费明细。':'销售比例 0.025 为示例（2.5%），请按实际约定修改。')+
          (origin.value==='blogger'?' 转介单价 × 1 表示全额计提，签单前需登记同币种的正单价。':'')+
          ' 系统自动补齐缺少的签约费用标准，默认允许部分付款和跨月。';
      }
      const drafts=new Map();
      let active;
      origin.onchange=()=>{
        if(active)drafts.set(active,Array.from(lines.children));
        active=origin.value;
        lines.replaceChildren(...(drafts.get(active)??[]));
        if(!drafts.has(active)) {
          if(previous?.lines.length)previous.lines.forEach(addLine);
          else {
            addLine({key:'sales_01',rate:'0.025'});
            if(active==='blogger')addLine({key:'blogger_01',category:'blogger',group:'blogger',payee:'blogger',basis:'referral_unit_price',rate:'1'});
          }
        }
        add.disabled=lines.childElementCount>=64;
        toggle();
      };
      mode.onchange=toggle;
      origin.onchange();
      return ({version,currency,effectiveFrom,effectiveUntil,precision,rounding})=>{
        const noCommission=mode.value==='waive';
        if(!noCommission && !lines.childElementCount)throw Error('请添加计费明细，或选择「不计提成」。');
        if(effectiveUntil && effectiveUntil<=effectiveFrom)throw Error('失效日须晚于生效日。');
        const rules=noCommission?[]:[...lines.children].map(row=>Object.fromEntries([...row.querySelectorAll('input:enabled,select:enabled')]
          .filter(input=>input.name!=='lookup').map(input=>[input.name,input.value.trim()])));
        return {department:dept,version,origin:origin.value,currency,effectiveFrom,effectiveUntil,precision:Number(precision),rounding,lines:rules,noCommission,
          replacesId:previous?.effective_from===effectiveFrom?previous.id:undefined};
      };
    });
  }

  const educationFacts=p=>facts({
    '临期提醒':`提前 ${p.near_days} 个自然日`,'开始算逾期':p.overdue_on_ddl?'到期当天':'到期次日',
    '进行中':p.open_statuses.join('、'),'已完成':p.completed_statuses.join('、'),
    '时区':p.timezone,'每周首日':schedule[p.week_start_iso-1],
    '跟进范围':p.denominator==='all'?'全部学生':p.due_service_statuses.join('、'),'零样本':p.zero_sample==='zero'?'显示为零':'显示为空'});
  const educationPane=box('admin-unit academic-settings',box('title',line(node('h2','教务统计'),tag(current?'已生效':'默认设置 · 待发布')),button(educationAction,education)),
    educationFacts(educationSettings));
  if(current) educationPane.append(detail('查看发布记录',...academic.map((p,i)=>detail(
    `版本 ${p.version} · ${i===0?'当前使用':'历史'} · ${time(p.published_at)}`,facts({'审批依据':p.approval}),educationFacts(p)))));
  content.append(educationPane,node('p','签约计费和费用标准按核准文件发布。展开各版可核对适用范围和审批依据。'));
  group('签约计费',commissions,commission,p=>{
    const row=detail([origins[p.origin],p.no_commission?'不计提成':p.lines.length+' 条计费明细',p.currency,p.effective_from+' 至 '+(p.effective_until||'长期'),p.version,p.replaced?'已替换':''].filter(Boolean).join(' · '),
      facts({'审批依据':p.approval_ref,'精度':p.precision_digits+' 位小数','舍入':rounding[p.rounding]}),
      ...p.lines.map(l=>node('p',l.key+' · '+fees[l.category]+' / '+groups[l.group]+' · '+payees[l.payee]+' '+(l.payeeId||'')+' · '+bases[l.basis]+' '+(l.amount||'× '+l.rate))));
    if(!p.replaced)row.append(button('修改签约计费',()=>commission(p)));
    return row;
  },node('p','分别配置销售自建和博主转介。无提成时，选择「不计提成」并提交。'));
  const permitted=Object.fromEntries(lessonTracks.map(t=>[tracks[t.track],[...new Set([...deliveryCategories.filter(c=>c.track===t.track).map(c=>c.label),...t.categories.map(c=>lessonKinds[c])])].join('、')]));
  group('费用标准',finance,scoped?null:()=>expense(),p=>{
    const lesson=p.kind==='lesson';
    const category=lesson?`${tracks[p.track]} / ${labelFor(p.category)}`:labelFor(p.category);
    const end=p.valid_until==='9999-12-31'?'长期':p.valid_until+'（不含）';
    const period=p.valid_from===p.valid_until?'同日替换':p.valid_from+' 至 '+end;
    const row=detail(`${p.version} · ${kinds[p.kind]} / ${category} · ${period}${p.replaced?' · 已替换':''}`,
      facts({'审批依据':p.approval_ref,'币种':p.currency,'每课时分钟':p.minutes_per_unit,'单价':p.rate,'精度':`${rounding[p.rounding]} · ${p.digits} 位小数`,
        '允许部分付款':yesNo(p.allow_partial),'允许跨月':yesNo(p.allow_cross_month)}));
    if (!scoped && !p.replaced) row.append(button('修改费用标准',()=>expense(p)));
    return row;
  },detail('授课类别配置 · 查看各方向许可范围',
    node('p',scoped?'部门默认课时费与结算规则由超级管理员发布。教务派师后请到「教师结算」核定老师报酬。':'合同模板类目已同步。选择「课时费」设置部门默认单价，选择「项目费」设置按项结算规则。'),facts(permitted)));
}
