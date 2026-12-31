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
const version={maxLength:96,placeholder:'按核准件填写'};
const show=(input,on)=>{input.parentElement.hidden=input.disabled=!on;};

export function ruleDesk({content,dept,policies,scoped,node,button,edit,field,detail,box,line,facts,tag,time,read,canManage}) {
  const {academic,fees:commissions,finance,lessonTracks,deliveryCategories=[]}=policies;
  const labelFor=key=>deliveryCategories.find(c=>c.category===key)?.label ??
    (key.startsWith('delivery:')?key.slice(9):lessonKinds[key]||fees[key]||key);
  function group(title, rows, add, render, intro) {
    const header=box('title',line(node('h2',title),tag(`${rows.length} 版`)));
    if(add) header.append(button('发布'+title,add));
    const pane=box('admin-unit',header);
    if (intro) pane.append(intro);
    if (!rows.length) pane.append(node('p','本部门尚未发布此类规则。'));
    rows.forEach((row,i)=>pane.append(render(row,i))); content.append(pane);
  }
  function education() {
    const p=academic[0];
    edit('发布教务统计',`${dept} · 发布后立即生效，不会追溯覆盖历史统计。状态名称须与实际业务一致，多个值用分号分隔。`,'policy',grid=>{
      const add=(name,attrs={})=>field(grid,name,name,attrs);
      add('版本号',{value:(p?.version??0)+1,readOnly:true});
      add('批准时间',{type:'datetime-local'});
      add('部门时区',{value:p?.timezone??'Asia/Shanghai'});
      add('每周首日',{choices:options(schedule),value:schedule[(p?.week_start_iso??1)-1]});
      add('临期自然日',{type:'number',min:0,value:p?.near_days});
      add('到期当日算逾期',{choices:options(['否','是']),value:yesNo(p?.overdue_on_ddl)});
      add('进行中状态集',{value:p?.open_statuses.join('；'),placeholder:'多个状态以分号分隔'});
      add('已完成状态集',{value:p?.completed_statuses.join('；')});
      const range=add('应跟进范围',{choices:options(['全部学生','按服务状态']),value:p?.denominator==='service_status'?'按服务状态':'全部学生'});
      add('零样本显示',{choices:options(['显示为空','显示为零']),value:p?.zero_sample==='zero'?'显示为零':'显示为空'});
      const due=add('应跟进服务状态',{value:p?.due_service_statuses.join('；')});
      range.onchange=()=>show(due,range.value==='按服务状态');range.onchange();
      return fields=>({department:dept,sheet:'统计规则',fields:{...fields,批准时间:fields.批准时间.replace('T',' ')}});
    });
  }
  function expense(previous) {
    edit('发布费用标准',`${dept} · 生效日含当天，失效日不含当天。相同方向和业务类别的有效期不能重叠。`,'policy',grid=>{
      const add=(name,attrs={})=>field(grid,name,name,attrs);
      const choose=values=>({'':'请选择',...options(values)});
      add('版本编号',version);
      const kind=add('费用类型',{choices:choose(Object.values(kinds)),value:previous?'课时费':''});
      const track=add('课时方向',{choices:{'':'按批准件选择',...tracks},value:previous?.track});
      const category=add('业务类别');
      const select=add('业务类别',{choices:{}});
      const minutes=add('标准分钟',{type:'number',min:1,max:2147483647});
      const amount=add('每课时单价',{inputMode:'decimal',pattern:'[0-9]{1,18}(\\.[0-9]{1,8})?'});
      const approval=add('审批依据',{maxLength:256,placeholder:'批准件编号或审批依据'});
      const hint=node('p','','fee-hint');
      grid.before(hint);
      function categoryChoices(project) {
        const linked=new Map(deliveryCategories.filter(c=>project||c.track===track.value).map(c=>[c.category,c.label]));
        const allowed=lessonTracks.find(t=>t.track===track.value)?.categories ?? [];
        select.replaceChildren(new Option(project?'请选择交付类目':'请选择授课类别',''));
        const group=(title,entries)=>{
          if(!entries.length)return;
          const g=node('optgroup');g.label=title;
          for(const [key,label] of entries)g.append(new Option(label,key));
          select.append(g);
        };
        group('合同交付类目',Array.from(linked));
        if(!project)group('其他授课类别',allowed.filter(c=>!linked.has(c)).map(c=>[c,lessonKinds[c]]));
        hint.textContent=project?'交付类目已从本部门合同模板和现有任务同步。请选择对应类目，无需填写合同价或老师报酬。':
          track.value?'已同步本方向交付类目。按标准分钟填写部门默认课时费，个人单价由负责人另行核定。':'选择课时方向后，系统自动列出对应的交付类目。';
      }
      track.onchange=()=>categoryChoices(false);
      kind.onchange=()=>{
        const lesson=kind.value==='课时费', project=kind.value==='项目费', known=lesson || project || kind.value==='签约费用';
        hint.textContent='';
        for (const input of [track,minutes,amount,approval]) show(input,lesson);
        show(category,!known);show(select,known);
        if (lesson) track.onchange();
        else if(project) categoryChoices(true);
        else if (known) select.replaceChildren(new Option('请选择费用类别',''),...Object.values(fees).map(v=>new Option(v,v)));
      };
      kind.onchange();
      if (previous) select.value=previous.category;
      add('生效日',{type:'date'}); add('失效日',{type:'date'});
      add('币种',{maxLength:3,pattern:'[A-Z]{3}',placeholder:'三位大写币种代码',value:previous?.currency??'CNY'});
      add('小数位',digits);
      add('舍入',{choices:choose(Object.values(rounding))});
      for (const name of ['允许部分付款','允许跨月']) add(name,{choices:choose(['否','是'])});
      return fields=>{
        if (fields.费用类型==='课时费') fields.课时方向=tracks[fields.课时方向];
        return {department:dept,sheet:'费用标准',fields};
      };
    });
  }
  function commission() {
    edit('发布签约计费',`${dept} · 从生效日开始按最新适用版本结算新签约。失效日不含当天。比例以小数填写，例如 2.5% 填 0.025。`,'commission',(grid,body)=>{
      field(grid,'版本编号','version',version);field(grid,'来源类型','origin',{choices:origins});
      field(grid,'币种','currency',currency);field(grid,'小数位','precision',digits);
      field(grid,'生效日','effectiveFrom',{type:'date'});field(grid,'失效日（可选）','effectiveUntil',{type:'date',optional:true});
      field(grid,'舍入','rounding',{choices:rounding});
      const lines=box('admin-lines');
      const add=button('添加计费明细',addLine);
      body.append(lines,add);
      function addLine() {
        const pane=box('admin-binding'), row=box('columns');
        const remove=button('删除本条',()=>{pane.remove();add.disabled=false;});
        pane.append(box('title',node('b','计费明细'),remove),row);lines.append(pane);
        field(row,'明细编号','key',{maxLength:64,placeholder:'同版内唯一'});
        field(row,'费用类别','category',{choices:fees}); field(row,'报表分组','group',{choices:groups});
        const payee=field(row,'受益人','payee',{choices:payees});
        const lookup=field(row,'查询本部门人员','lookup',{type:'search',optional:true,placeholder:'输入姓名或工号'});
        const matches=field(row,'指定人员','payeeId',{choices:{'':'请先查询人员'}});
        let seq=0;
        const search=button('查询人员',async()=>{
          const current=++seq;
          matches.replaceChildren(new Option('读取中…',''));
          try {
            const rows=await read('people',{department:dept,q:lookup.value.trim()});
            if (current!==seq) return;
            const choices=rows.filter(x=>!x.disabled && canManage(x) && x.bindings.some(b=>b.department===dept && b.state==='current'));
            matches.replaceChildren(new Option(!choices.length?'未找到有效人员':rows.length>30?'仅显示前 30 项，请缩小范围':'请选择人员',''),
              ...choices.slice(0,30).map(x=>new Option(`${x.name} · ${x.identifiers[0]}`,x.id)));
          } catch(error) { if (current===seq) matches.replaceChildren(new Option(error.message,'')); }
        });
        lookup.oninput=()=>{seq++;matches.replaceChildren(new Option('请重新查询人员',''));};
        lookup.parentElement.append(search);
        payee.onchange=()=>{for (const input of [lookup,matches]) show(input,payee.value==='explicit');};payee.onchange();
        const basis=field(row,'计算基数','basis',{choices:bases});
        const amount=field(row,'固定金额','amount',{inputMode:'decimal'});
        const rate=field(row,'比例','rate',{inputMode:'decimal'});
        basis.onchange=()=>{show(amount,basis.value==='fixed_amount');show(rate,amount.disabled);};basis.onchange();
        add.disabled=lines.childElementCount>=64;
      }
      addLine();
      return ({version,origin,currency,effectiveFrom,effectiveUntil,precision,rounding})=>{
        if (!lines.childElementCount) throw Error('至少需要一条计费明细。');
        const rules=[...lines.children].map(row=>Object.fromEntries([...row.querySelectorAll('input:enabled,select:enabled')]
          .filter(input=>input.name!=='lookup').map(input=>[input.name,input.value.trim()])));
        return {department:dept,version,origin,currency,effectiveFrom,effectiveUntil,precision:Number(precision),rounding,lines:rules};
      };
    });
  }
  content.append(node('p','仅依据已核准文件发布。新版本会保留历史记录，不能原地改写或删除。展开各版核对适用范围和审批依据。'));
  group('教务统计',academic,education,(p,i)=>detail(`版本 ${p.version} · ${i===0?'当前使用':'历史'} · ${time(p.published_at)}`,facts({
    '审批依据':p.approval,'时区':p.timezone,'每周首日':schedule[p.week_start_iso-1],'临期自然日':p.near_days,'当日算逾期':yesNo(p.overdue_on_ddl),
    '进行中':p.open_statuses.join('、'),'已完成':p.completed_statuses.join('、'),'跟进范围':p.denominator==='all'?'全部学生':p.due_service_statuses.join('、'),'零样本':p.zero_sample==='zero'?'显示为零':'显示为空'})));
  group('签约计费',commissions,commission,p=>detail(`${p.version} · ${origins[p.origin]} · ${p.currency} · ${p.effective_from} 至 ${p.effective_until || '长期'}`,
    facts({'审批依据':p.approval_ref,'精度':`${rounding[p.rounding]} · ${p.precision_digits} 位小数`}),
    ...p.lines.map(l=>node('p',`${l.key} · ${fees[l.category]} / ${groups[l.group]} · ${payees[l.payee]} ${l.payeeId || ''} · ${bases[l.basis]} ${l.amount || '× '+l.rate}`))));
  const permitted=Object.fromEntries(lessonTracks.map(t=>[tracks[t.track],[...new Set([...deliveryCategories.filter(c=>c.track===t.track).map(c=>c.label),...t.categories.map(c=>lessonKinds[c])])].join('、')]));
  group('费用标准',finance,scoped?null:()=>expense(),p=>{
    const lesson=p.kind==='lesson';
    const category=lesson?`${tracks[p.track]} / ${labelFor(p.category)}`:labelFor(p.category);
    const row=detail(`${p.version} · ${kinds[p.kind]} / ${category} · ${p.valid_from} 至 ${p.valid_until}（不含）`,
      facts({'审批依据':p.approval_ref,'币种':p.currency,'每课时分钟':p.minutes_per_unit,'单价':p.rate,'精度':`${rounding[p.rounding]} · ${p.digits} 位小数`,
        '允许部分付款':yesNo(p.allow_partial),'允许跨月':yesNo(p.allow_cross_month)}));
    if (lesson && !scoped) row.append(button('为此授课类别发布新版',()=>expense(p)));
    return row;
  },detail('授课类别配置 · 查看各方向许可范围',
    node('p',scoped?'部门默认课时费与结算规则由超级管理员发布。教务派师后请到「教师结算」核定老师报酬。':'合同模板类目已同步。选择「课时费」设置部门默认单价，选择「项目费」设置按项结算规则。'),facts(permitted)));
}
