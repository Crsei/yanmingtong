import { ruleDesk } from './rules.js';

const staff = { director:'部门负责人', academic:'教务', advisor:'学管', teacher:'课任老师', finance:'财务', sales:'销售', blogger:'博主', editor:'内容审核' };
const roles = { ...staff, student:'学生', guest:'游客' };
const lessons = { paper:'论文', portfolio:'作品集', competition:'竞赛', patent:'专利', writing:'文书', interview:'面试', other:'其他' };
const payees = { teacher:'教师', fixed:'固定人员', frontend:'前端人员', vendor:'供应商' };
const advisorCapabilities = { register:'学生建档', assign:'新增派师', feeView:'查看课次费用' };
const events = {
  'department.academic_heads':'设置专业教务负责人', 'system.bootstrap':'初始化超级管理员', 'system.overview':'查看部门概览', 'system.overview.all':'查看系统概览',
  'system.offer':'登记游客报价', 'offer.publish':'游客商品上架', 'offer.withdraw':'游客商品下架',
  'system.student':'学生建档', 'system.assignment':'分配授课老师', 'system.lesson':'登记授课记录',
  'student.login.create':'开通学生登录账号', 'student.login.reset':'重置学生临时密码',
  'system.studentProfile':'更正学生档案', 'teaching.lesson.create':'教师登记授课', 'system.lessonCorrection':'授课更正说明',
  'system.lessonAttendance':'补交参会截图',
  'system.lessonDuration':'补录授课时长',
  'non_hourly.create':'登记非课时记录', 'non_hourly.verify':'核验非课时记录', 'non_hourly.reject':'驳回非课时记录',
  'finance.read_access.grant':'授予跨部门只读权限', 'finance.read_access.revoke':'撤销跨部门只读权限',
  'finance.department.enable':'设为财务部门', 'finance.department.disable':'取消财务部门标记',
  'contract.import.grant':'允许批量导入合同', 'contract.import.revoke':'关闭批量导入合同',
  'edu.advisor_access.grant':'授予学管能力', 'edu.advisor_access.revoke':'撤销学管能力',
  'advising.student.create':'学管本人建档', 'advising.assignment.create':'学管新增派师', 'advising.profile.update':'学管完善档案',
  'system.workspace':'查看全局工作台', 'system.preview':'切换只读岗位', 'system.preview_end':'返回系统管理',
  'session.login':'登录', 'session.logout':'退出', 'session.rotate':'轮换会话', 'session.preview':'切换预览', 'session.switch':'切换工作身份',
  'account.provision':'开通账号', 'account.reset_password':'重置密码', 'account.change_password':'本人改密', 'account.disable':'停用账号',
  'account.enable':'恢复账号', 'account.rename':'修改姓名', 'department.create':'新建部门', 'department.rename':'部门更名',
  'major.create':'新建专业', 'major.rename':'专业更名', 'binding.grant':'授予岗位', 'binding.revoke':'撤销岗位',
  'edu.policy.publish':'发布教务规则', 'edu.eligibility.enable':'授予教师资格', 'edu.eligibility.disable':'停止教师资格',
  'edu.delivery.assign':'调整派师', 'edu.service.create':'新增服务', 'edu.delivery.update':'变更交付', 'edu.plan.update':'变更规划',
  'edu.ticket.create':'发起问题', 'edu.ticket.close':'关闭问题', 'edu.delivery.remind':'催办交付', 'notification.read':'标记已读',
  'batch.import':'批量导入', 'batch.correct':'更正导入数据', 'export.workbook':'导出工作簿', 'contract.create':'新建合同',
  'lead.create':'创建客户', 'lead.sign':'签约', 'lead.follow':'客户跟进', 'lead.update_plan':'保存初始服务',
  'contract.template.publish':'发布合同交付规则', 'delivery.price':'设置交付教师结算', 'delivery.project_budget':'登记交付项目费预算',
  'fee_policy.publish':'发布签约计费', 'finance.config.insert':'新增财务配置', 'finance.receipt':'登记收款',
  'finance.submit':'提交费用', 'finance.pay':'登记实付', 'finance.settle':'月度结算', 'department.announcement.publish':'发布部门公告',
};
const changedFields = { teacher_binding_id:'教师身份', advisor_binding_id:'学管身份', deadline:'截止日期', status:'交付状态', service_status:'服务状态',
  target:'目标', target_school:'目标院校', content:'交付内容', notes:'备注', kind:'类别', major_id:'专业', cohort:'届别', class_type:'班型', destination:'去向', level:'层次', entry_date:'入学日' };
const time = s => new Date(s).toLocaleString('zh-CN', { hour12:false });

// These helpers have no dependency on the local operator entrypoint or its credential.
export function node(tag, text, className) {
  const el = document.createElement(tag);
  if (text !== undefined) el.textContent = text;
  if (className) el.className = className;
  return el;
}
export function button(label, action) {
  const el = node('button', label);
  el.type = 'button';
  el.onclick = action;
  return el;
}
export function table(labels, rows) {
  const wrapper = node('div', undefined, 'scroll');
  const el = node('table'); const header = el.createTHead().insertRow();
  labels.forEach(label => header.append(node('th', label)));
  const body = el.createTBody();
  for (const values of rows) {
    const row = body.insertRow();
    values.forEach(value => row.insertCell().append(value ?? '—'));
  }
  wrapper.append(el);
  return wrapper;
}

export function createAdmin({ request, root, actor, ruleDepartment }) {
  const scoped = !!actor?.departmentAdmin;
  const canManage = user => !user.preview && !user.readOnly && !user.systemAdmin && user.id !== actor?.userId;
  let section, units, generation = 0, activeDept = ruleDepartment?.current ?? '', operator = '';
  let query = {}, page = 0, cursors = [], reload;
  const box = (cls,...children) => { const x = node('div',undefined,cls); x.append(...children); return x; };
  const tag = text => node('span',text,'admin-tag');
  const detail = (title,...children) => { const x = node('details'); x.append(node('summary',title),...children); return x; };
  const line = (...children) => box('admin-line', ...children);
  const facts = entries => {
    const x = node('dl');
    for (const [label,value] of Object.entries(entries)) {
      if (value != null && value !== '') x.append(node('dt',label),node('dd',value));
    }
    return x;
  };
  function field(parent, label, name, options = {}) {
    const wrap = node('label',label);
    const { choices, value, optional, ...attrs } = options;
    const input = node(choices ? 'select' : 'input');
    if (choices) for (const [key,text] of Object.entries(choices)) input.add(new Option(text,key));
    Object.assign(input, { name, required:!optional, ...attrs });
    if (value != null) input.value = value;
    wrap.append(input); parent.append(wrap);
    return input;
  }
  const departmentChoices = () => Object.fromEntries(units.map(d=>[d.code, `${d.name} · ${d.code}`]));
  async function read(path, args = {}) {
    const params = new URLSearchParams();
    for (const [key,value] of Object.entries(args)) {
      const text = String(value).trim();
      if (text) params.set(key,text);
    }
    try {
      const response = await request('admin/'+path+(params.size?'?'+params:''));
      return await response.json();
    } catch (error) {
      if (error instanceof TypeError) throw Error('暂时无法连接服务，请检查网络后重试。');
      if (error instanceof SyntaxError) throw Error('未能读取服务返回的数据，请重新加载。');
      throw error;
    }
  }
  function edit(title, help, route, setup, saved) {
    const modal = node('dialog',undefined,'admin-dialog');
    modal.setAttribute('aria-label',title);
    const form = node('form'); form.autocomplete='off';
    const body = node('fieldset');
    const cancel = button('取消',()=>modal.close());
    const submit = node('button','确认提交','primary'); submit.type='submit';
    const error = node('p',undefined,'error'); error.role='alert';
    const grid = box('columns');
    body.append(node('h2',title),node('p',help,'admin-note'),grid);
    const get = setup(grid,body,{submit,error});
    const operatorRow=box('admin-operator');
    field(operatorRow,'经办人','operator',actor
      ? {value:actor.displayName,readOnly:true}
      : {maxLength:64,value:operator,placeholder:'记录在操作日志'});
    body.append(operatorRow,error,box('admin-line admin-footer',cancel,submit));
    form.append(body); modal.append(form); root.append(modal);
    modal.onclose=()=>modal.remove();
    modal.oncancel=e=>{ if (body.disabled) e.preventDefault(); };
    form.onsubmit=async e=>{
      e.preventDefault(); if (body.disabled) return;
      error.textContent='';
      const values = Object.fromEntries(new FormData(form));
      const {operator:who,...fields} = values;
      try {
        const data=get(fields);
        body.disabled=true; submit.textContent='正在提交…';
        await request('admin/'+route, JSON.stringify(actor ? {data} : {operator:who,data}));
        if (!modal.isConnected) return;
        if (!actor) operator=who.trim();
        modal.close();
        if (saved) {
          saved(data);
          return;
        }
        if (route==='create') { query={department:data.department}; page=0; }
        await reload(`${title}已完成，可前往操作日志核对。`);
      } catch (cause) {
        if (!modal.isConnected) return;
        error.textContent = cause instanceof TypeError ? '连接中断，请先核对操作日志，不要重复提交。' : cause.message;
        body.disabled=false; submit.textContent='确认提交'; error.scrollIntoView({block:'nearest'});
      }
    };
    modal.showModal();
  }
  function editUnit(parent='', unit, saved) {
    const noun = parent ? '专业' : '部门';
    const name = units.find(d=>d.code===parent)?.name;
    const note = saved ? `提交后立即创建${noun}并返回员工表单，取消员工录入不会删除已建${noun}。` : '';
    edit((unit?'修改':'新建')+noun, (parent?`${name} · ${parent}。`:'')+'编码供填报、授权使用，保存后不能更改。'+note, 'unit', grid=>{
      field(grid,noun+'编码','code',{pattern:'[A-Za-z0-9][A-Za-z0-9_\\-]{0,47}',maxLength:48,readOnly:!!unit,value:unit?.code,placeholder:parent?'如 VISUAL':'如 DESIGN、SALES、FINANCE',title:'首位为英文字母或数字，可用下划线和短横线；字母转为大写'});
      field(grid,noun+'名称','name',{maxLength:128,value:unit?.name,placeholder:parent?'如 视觉传达':'如 设计部'});
      return ({code,name})=>({parent,code:code.toUpperCase(),name:name.trim(),oldName:unit?.name});
    }, saved);
  }
  function organization() {
    const head=box('title',node('h2',scoped?'本部门与专业':`共 ${units.length} 个部门`));
    if (!scoped) head.append(button('新建部门',()=>editUnit()));
    const content=box('card',head,node('p','部门和专业按编码区分。先建立部门，再为员工授权；负责人由有效的负责人岗位确定。'));
    for (const d of units) {
      const actions=line(button('新增专业',()=>editUnit(d.code)),button('部门更名',()=>editUnit('',d)));
      if (actor && !scoped) {
        const title=d.financeDepartment?'取消财务部门标记':'设为财务部门';
        actions.append(button(title,()=>edit(title,`${d.name} · ${d.code}。${d.financeDepartment?'本部门负责人将失去全公司财务只读权限。':'本部门所有负责人将可查看全公司财务账目。'}财务岗位仍可查看全部部门。此操作不改变审核、收付款或分红权限。`,
          'financeDepartment',()=>()=>({department:d.code,enabled:!d.financeDepartment}))));
      }
      const row=box('admin-unit',box('title',line(node('strong',d.name),tag(d.code)),actions),
        node('p',`${d.members} 个有效账号  ·  负责人：${d.directors || '尚未授权'}`),node('p',`部门编号：${d.id}`));
      const tracks=['设计','理工','文科'];
      const heads=d.heads||{};
      const roster=d.academics||[];
      const choices={'':'请选择教务',...Object.fromEntries(roster.map(b=>[b.id,b.name+' · '+b.id.slice(0,8)]))};
      actions.append(button('设置教务负责人',()=>edit('设置教务负责人',d.name+' · 为三个专业各选择一名不同的本部门教务。首次保存会补建对应专业，教务将仅能查看自己专业的学生。未定专业的历史学生需先核对。','academicHeads',grid=>{
        for (const track of tracks) field(grid,track+'教务负责人',track,{choices,value:choices[heads[track]]?heads[track]:''});
        return fields=>({department:d.code,heads:fields,previous:heads});
      })));
      row.append(node('p',tracks.map(t=>t+'教务：'+(roster.find(b=>b.id===heads[t])?.name||'未设置')).join('　')));
      if (d.majors.length) row.append(line(...d.majors.map(m=>button(`${m.name} · ${m.code}`,()=>editUnit(d.code,m)))));
      content.append(row);
    }
    return content;
  }
  function lessonChoices() {
    const qualifications=node('fieldset',undefined,'admin-qualifications');
    qualifications.append(node('legend','授课资格（按核准范围勾选，未授予的类别不能派师）'));
    const options=line();
    for (const [kind,text] of Object.entries(lessons)) {
      const item=node('label');
      const check=node('input'); check.type='checkbox'; check.value=kind;
      item.append(check,text); options.append(item);
    }
    qualifications.append(options);
    return {qualifications,selected:()=>[...options.querySelectorAll('input:checked')].map(x=>x.value)};
  }
  function position(grid, employee) {
    const departments=box('admin-choice');
    grid.append(departments);
    // The directory filter is not a grant decision. Submit the displayed code
    // so a change of roster cannot silently redirect an open form.
    const current=new Set(employee?.bindings.filter(b=>b.state==='current' && b.role in staff).map(b=>b.department));
    const inherited=scoped ? units[0].code : current.size===1 ? current.values().next().value : '';
    const choices=departmentChoices();
    if (inherited && !scoped) choices[inherited]=`沿用：${choices[inherited]}`;
    const dept=field(departments,inherited && !scoped?'所属部门（可选）':'所属部门','department',{
      choices:inherited ? choices : {'':'请选择部门',...choices},
      value:employee || scoped ? inherited : query.department || '', optional:!!inherited && !scoped,
    });
    if (employee && !inherited) departments.append(node('small',current.size
      ? '员工在多个部门任职，请选择本次授权的部门。' : '没有可沿用的在岗部门，请选择本次授权的部门。','admin-note'));
    const roleChoices={'':'请选择系统权限',...staff};
    if (scoped) {
      delete roleChoices.finance;
      delete roleChoices.director;
    }
    const role=field(grid,'岗位','role',{choices:roleChoices});
    const ranges=box('admin-choice');
    grid.append(ranges);
    const major=field(ranges,'授权范围','major',{choices:{},optional:true});
    field(grid,'公司职务（可选）','title',{optional:true,maxLength:80,placeholder:'如 副主管、合同台账，不改变权限'});
    const {qualifications,selected}=lessonChoices();
    const advisorRights=node('fieldset',undefined,'admin-qualifications');
    advisorRights.append(node('legend','学管能力（分别授权，默认均关闭；仅限本人负责及授权专业）'));
    const advisorOptions=line();
    for (const [capability,text] of Object.entries(advisorCapabilities)) {
      const item=node('label'), check=node('input');
      check.type='checkbox'; check.value=capability;
      item.append(check,text); advisorOptions.append(item);
    }
    advisorRights.append(advisorOptions);
    const created=node('span',undefined,'admin-created'); created.role='status';
    const addMajor=button('新增专业',()=>editUnit(dept.value,null,({code,name})=>{
      units.find(d=>d.code===dept.value).majors.push({code,name});
      sync(); major.value=code;
      created.textContent=`已新建并选中专业：${name}。`;
    }));
    ranges.append(addMajor);
    if (!scoped) departments.append(button('新建部门',()=>editUnit('',null,({code,name})=>{
      units.push({code,name,majors:[]});
      const label=`${name} · ${code}`;
      dept.add(new Option(label,code));
      root.querySelector('.admin-filters select[name=department]').add(new Option(label,code));
      dept.value=code; sync();
      created.textContent=`已新建并选中部门：${name}。`;
    })));
    const sync=()=>{
      const majors = units.find(d=>d.code===dept.value)?.majors ?? [];
      major.replaceChildren(new Option('整个部门',''));
      major.disabled = !['teacher','advisor'].includes(role.value);
      addMajor.hidden=major.disabled;
      addMajor.disabled=!dept.value;
      if (!major.disabled) for (const m of majors) major.add(new Option(m.name+' · '+m.code,m.code));
      qualifications.hidden=role.value!=='teacher';
      advisorRights.hidden=role.value!=='advisor';
      created.textContent='';
    };
    dept.onchange=role.onchange=sync; sync();
    grid.append(created,qualifications,advisorRights);
    field(grid,'失效时间（可选，本机时间）','until',{type:'datetime-local',optional:true});
    return ()=>({
      qualifications:selected(),
      advisorAccess:[...advisorOptions.querySelectorAll('input:checked')].map(x=>x.value),
    });
  }
  async function crossTeaching(u, trigger, message) {
    trigger.disabled=true;
    message.textContent='正在读取授课部门…';
    try {
      const targets=await read('teachingDepartments',{q:u.id});
      if (!trigger.isConnected) return;
      message.textContent='';
      const help=`首个授课部门为${u.teachingHome}。授权后，教师可切换到授课部门工作。收款对象需按部门单独登记。`;
      edit('跨部门授课 · '+u.name,help,'crossTeach',(grid,body,{submit,error})=>{
        const existing=box('admin-qualifications');
        for (const d of targets) for (const b of d.current) {
          const revoke=button('撤销授课',()=>{
            body.closest('dialog').close();
            account('revoke',u,{...b,role:'teacher',departmentName:d.name});
          });
          existing.append(line(node('strong',d.name),node('span',b.major||'整个部门'),node('span',b.until?'至 '+time(b.until):'长期'),revoke));
        }
        if (existing.childElementCount) {
          existing.prepend(node('p','已授权的其他部门'));
          grid.append(existing);
        }
        const available=targets.filter(d=>!d.current.length);
        if (!available.length) {
          grid.append(node('p','暂无可新增的授课部门。','admin-qualifications'));
          submit.hidden=true;
          return ()=>{ throw Error('暂无可新增的授课部门。'); };
        }
        const choices=Object.fromEntries(available.map(d=>[d.code,d.name+' · '+d.code]));
        const department=field(grid,'授课部门','department',{choices:{'':'请选择部门',...choices},value:''});
        const major=field(grid,'授权范围','major',{choices:{},optional:true});
        const {qualifications,selected}=lessonChoices();
        const missingQualification='请至少选择一项授课资格。';
        qualifications.onchange=()=>{
          if (selected().length && error.textContent===missingQualification) error.textContent='';
        };
        grid.append(qualifications);
        field(grid,'失效时间（可选，本机时间）','until',{type:'datetime-local',optional:true});
        department.onchange=()=>{
          const d=available.find(x=>x.code===department.value);
          major.replaceChildren(new Option('整个部门',''));
          major.disabled=!d;
          for (const m of d?.majors??[]) major.add(new Option(m.name+' · '+m.code,m.code));
        };
        department.onchange();
        return ({department,major,until})=>{
          const kinds=selected();
          if (!kinds.length) throw Error(missingQualification);
          return {id:u.id,version:u.version,department,major,qualifications:kinds,until:until?new Date(until).toISOString():undefined};
        };
      });
    } catch (error) {
      message.textContent=error.message;
    } finally {
      trigger.disabled=false;
    }
  }
  function account(action,u,b) {
    const titles={create:'新增员工',rename:'修改姓名',grant:'添加岗位',disable:'停用账号',enable:'重新启用',reset:'重置密码',revoke:'撤销岗位',payee:'登记收款对象'};
    const intro={create:'姓名唯一时可用姓名和密码登录。登录标识留空会自动分配备用工号；请单独交付临时密码，首次登录须改密。',rename:'改名后可用新的唯一姓名登录，原工号、手机号或邮箱不变。',grant:'立即生效。专业范围仅适用于课任老师和学管。',
      disable:'立即退出全部设备，暂停所有岗位。请同步移交该员工负责的工作。',enable:'恢复所有仍有效的岗位并设置临时密码。请先核对岗位范围。',
      reset:'重置会退出全部设备。请私下交付临时密码，下次登录必须改密。',revoke:'仅收回所选岗位并立即退出该身份。重新授权不会恢复原绑定的任务。',payee:'登记核准的收款关系，不生成费用或付款。此关系保留财务历史。'};
    const subject=u?` · ${u.name}（${u.identifiers[0]}）`:'';
    const scope=b?`${b.departmentName} / ${roles[b.role]} / ${b.major || '整个部门'}。`:'';
    edit(titles[action]+subject,scope+intro[action],action,grid=>{
      if (action==='create' || action==='rename') {
        const name=field(grid,'姓名','name',{value:u?.name,maxLength:128});
        const login=action==='create' && field(grid,'登录标识（可选）','identifier',{optional:true,maxLength:254,placeholder:'留空自动分配工号'});
        const warning=node('p',undefined,'admin-name-warning'); warning.role='status'; grid.append(warning);
        let timer;
        name.oninput=()=>{
          clearTimeout(timer);
          const q=name.value.trim();
          warning.textContent='';
          if (login) login.required=false;
          if (!q || q===u?.name) return;
          timer=setTimeout(async()=>{
            if (!name.isConnected) return;
            try {
              const [result]=await read('nameCheck',{q});
              if (!name.isConnected || q!==name.value.trim() || !result.taken) return;
              warning.textContent=login ? '存在重名或姓名与工号冲突。请填写独立工号、手机号或邮箱，同名员工需分别使用登录标识。' : '存在重名或姓名与工号冲突，改名后请通知同名员工使用各自的登录标识。';
              if (login) login.required=true;
            } catch (cause) {
              if (name.isConnected && q===name.value.trim()) warning.textContent=cause.message;
            }
          },250);
        };
      }
      const qualifications=['grant','create'].includes(action) ? position(grid,u) : null;
      if (['reset','create','enable'].includes(action)) {
        const attrs={type:'password',autocomplete:'new-password',minLength:12,placeholder:'至少 12 个字符'};
        field(grid,'临时密码','password',attrs); field(grid,'再次输入临时密码','confirm',attrs);
      }
      if (action==='payee') {
        const options=Object.fromEntries(u.bindings.filter(x=>x.state==='current' && x.role in staff).map(x=>[x.department,x.departmentName]));
        field(grid,'核准部门','department',{choices:options}); field(grid,'收款类别','kind',{choices:u.readOnly?{teacher:payees.teacher}:payees});
      }
      return ({confirm,until,...data})=>{
        if (data.password!==confirm) throw Error('两次输入的密码不一致。');
        if (data.role==='teacher') data.qualifications=qualifications().qualifications;
        if (data.role==='advisor') data.advisorAccess=qualifications().advisorAccess;
        return {...data,until:until?new Date(until).toISOString():undefined,id:u?.id,version:u?.version,binding:b?.id};
      };
    });
  }
  function qualification(u,b,kind) {
    const previous=b.qualifications.find(x=>x.kind===kind);
    const enabled=!previous?.enabled;
    edit((enabled?'授予':'停止')+lessons[kind]+'资格',`${u.name} · ${b.departmentName} · ${b.major || '整个部门'}。资格会影响现有任务的可见性与派师候选。`,'qualify',()=>()=>({id:u.id,version:u.version,binding:b.id,kind,enabled,revision:previous?.revision??0}));
  }
  function advisorAccess(u,b,capability) {
    const previous=b.advisorAccess.find(x=>x.capability===capability);
    const enabled=!previous?.enabled;
    edit((enabled?'授予':'撤销')+advisorCapabilities[capability],`${u.name} · ${b.departmentName} · ${b.major || '整个部门'}。仅作用于此在岗绑定；撤销立即生效，不影响周跟进和本人负责计划的非敏感档案维护。`,'advisorAccess',()=>()=>({id:u.id,version:u.version,binding:b.id,capability,enabled,revision:previous?.revision??0}));
  }
  function person(u) {
    const current=u.bindings.filter(b=>b.state==='current');
    const editable = canManage(u);
    const summary = line(node('strong',u.name),node('span',u.identifiers.join(' / ')),tag(u.disabled?'已停用':u.temporary?'待改密':'可用'));
    if (u.systemAdmin) summary.append(tag('超级管理员'));
    if (u.duplicateName) summary.append(tag('重名 · 使用登录标识'));
    if (u.preview) summary.append(tag('预览管理员'));
    if (u.id===actor?.userId) summary.append(tag('本人'));
    const x=node('details',undefined,'admin-person'); const head=node('summary');
    head.append(summary,node('small',current.map(b=>`${b.departmentName} · ${roles[b.role]}${b.title?' · '+b.title:''}${b.major?' / '+b.major:''}`).join('　') || '暂无有效岗位'));
    x.append(head,node('p','账号编号：'+u.id));
    if (!editable) x.append(node('p',u.localTeaching
      ? '跨部门账号。可管理本部门教师岗位、授课资格和教师收款关系。账号信息由超级管理员维护。'
      : '受保护账号，仅可查看。'));
    const actions=[];
    if (editable) {
      if (u.disabled) actions.push(button('重新启用',()=>account('enable',u)));
      else actions.push(button('添加岗位',()=>account('grant',u)),button('修改姓名',()=>account('rename',u)),button('重置密码',()=>account('reset',u)),button('停用账号',()=>account('disable',u)));
    }
    if (actor && u.teachingHome && (editable || u.localTeaching)) {
      const message=node('span'); message.role='status';
      const cross=button('跨部门授课',()=>crossTeaching(u,cross,message));
      actions.push(cross,message);
    }
    if ((editable || u.localTeaching) && !u.disabled && current.some(b=>b.role in staff)) actions.push(button('登记收款对象',()=>account('payee',u)));
    if (actions.length) x.append(line(...actions));
    if (u.payees.length) x.append(node('p','收款关系：'+u.payees.map(p=>p.department+' / '+payees[p.kind]).join('、')));
    for (const b of u.bindings) {
      const label = `${b.departmentName} · ${roles[b.role]} · ${b.major || '整个部门'}${b.title?' · '+b.title:''}`;
      const top = line(node('b',label),tag(({current:u.disabled?'暂停':'生效中',planned:'待生效',expired:'已失效'})[b.state]));
      const canEditJob=editable || (u.localTeaching && b.role==='teacher');
      if (b.state==='current' && canEditJob) top.append(button('撤销岗位',()=>account('revoke',u,b)));
      const row=box('admin-binding',top,node('p',`${time(b.from)} 至 ${b.until?time(b.until):'长期'} · ${b.id}`));
      if (b.role==='teacher' && b.state==='current' && !u.disabled && canEditJob) {
        const kinds=line(node('span','授课资格'));
        for (const [k,label] of Object.entries(lessons)) {
          const yes=b.qualifications.some(q=>q.kind===k && q.enabled);
          const option=button(`${label} · ${yes?'已授予':'未授予'}`,()=>qualification(u,b,k));
          option.setAttribute('aria-pressed',String(yes)); kinds.append(option);
        }
        row.append(kinds);
      }
      if (b.role==='advisor' && b.state==='current' && !u.disabled && editable) {
        const rights=line(node('span','学管能力'));
        for (const [capability,label] of Object.entries(advisorCapabilities)) {
          const yes=b.advisorAccess.some(a=>a.capability===capability && a.enabled);
          const option=button(`${label} · ${yes?'已授予':'未授予'}`,()=>advisorAccess(u,b,capability));
          option.setAttribute('aria-pressed',String(yes)); rights.append(option);
        }
        row.append(rights);
      }
      if (actor && !scoped && editable && b.contractAccess) {
        const {enabled,revision}=b.contractAccess;
        const toggle=button(`允许批量导入合同 · ${enabled?'已开启':'已关闭'}`,()=>{
          const scope=`${u.name} · ${label}。`;
          edit(enabled?'关闭批量导入合同':'允许批量导入合同',scope+(enabled
            ?'关闭后，此岗位不能再预检或确认导入合同，不影响已导入的数据。'
            :'本人使用此岗位可在工作台批量导入各业务部门的已签合同。仅限合同，不授予收款导入、财务查看或系统管理权限。'),
            'contractAccess',()=>()=>({id:u.id,version:u.version,binding:b.id,enabled:!enabled,revision}));
        });
        toggle.setAttribute('role','switch');
        toggle.setAttribute('aria-label','允许批量导入合同');
        toggle.setAttribute('aria-checked',String(enabled));
        row.append(line(toggle));
      }
      if (b.state==='current' && !u.disabled && (b.role==='finance' || (b.role==='director' && units.some(d=>d.code===b.department && d.financeDepartment)))) {
        row.append(node('p','本人登录可查看全公司财务账目，不含跨部门办理或专项分红权限。','admin-note'));
      }
      x.append(row);
    }
    return x;
  }
  function auditRow(x) {
    const who=x.actor || x.operator || x.database;
    const changes=Object.entries(x.changes ?? {}).map(([key,v])=>[changedFields[key] || key, v===true?'已变更':v.map(value=>value ?? '无').join(' → ')]);
    const values = facts({'日志编号':x.id,'发生时间':time(x.time),'业务操作人':x.actor,'业务账号':x.account,'部门':x.department,'岗位':roles[x.role],'身份编号':x.binding,
      '登记经办人':x.operator,'数据库主体':x.database,'操作代码':x.action,'对象':x.type,'对象编号':x.object,'版本':x.version,'变更摘要':x.summary,'操作说明':x.reason});
    const record=detail(events[x.action] || x.action,values);
    if (changes.length) record.append(table(['变更字段','变更内容'],changes));
    return [time(x.time),who,record,x.summary || x.reason];
  }
  async function list(content, serial) {
    const people=section==='people';
    const form=node('form',undefined,'admin-filters');
    field(form,people?'姓名或登录标识':'经办人、账号或对象编号、事由','q',{value:query.q,type:'search',maxLength:120,optional:true});
    if (people) {
      field(form,'部门','department',{choices:scoped ? departmentChoices() : {'':'所有部门',...departmentChoices()},optional:true,value:scoped ? units[0].code : query.department});
      field(form,'岗位','role',{choices:{'':'所有岗位',...roles},value:query.role,optional:true});
    } else {
      field(form,'操作类别','action',{choices:{'':'所有类别','system.':'系统管理','account.':'账号','binding.':'岗位','session.':'登录与退出','department.':'部门','major.':'专业','batch.':'导入与更正','export.':'导出','edu.':'教务','fee_policy.':'签约规则','contract.template.':'合同模板','delivery.':'交付结算','finance.':'财务','lead.':'客户','student.':'学生','teaching.':'教学'},optional:true,value:query.action});
      for (const [k,name] of [['from','起始日'],['until','截止日']]) field(form,name,k,{value:query[k],type:'date',optional:true});
    }
    form.append(node('button','查询','primary'),button('重置',()=>{query={};page=0;cursors=[];reload();}));
    form.onsubmit=e=>{e.preventDefault();query=Object.fromEntries(new FormData(form));page=0;cursors=[];reload();};
    const head=box('title',node('h2',people?'账号名录':'变更记录'));
    if (people) {
      const add=button('新增员工',()=>account('create')); add.className='primary';
      if (scoped) {
        head.append(add,node('p','首个授课部门可授权教师到其他部门授课。各部门管理本部门的授课资格和教师收款关系。跨部门账号的改密、停用请联系超级管理员。','admin-note'));
      } else {
        head.append(line(button('新建部门',()=>editUnit()),add));
        if (units.length<=1) head.append(node('p','下拉框只列出已建部门。可在新增员工时直接新建部门，无需退出表单。','admin-note'));
      }
    }
    content.append(head,form);
    const params={...query};
    if (people) params.offset=page*30;
    else {
      if (page) params.cursor=cursors[page];
      for (const name of ['from','until']) if (params[name]) {
        const t=new Date(params[name]+'T00:00:00'); if (name==='until') t.setDate(t.getDate()+1);
        params[name]=t.toISOString();
      }
    }
    const items=await read(section,params);
    if (serial!==generation) return;
    const rows=items.slice(0,30);
    if (!items.length) content.append(node('p',people?'没有符合条件的账号。':'没有符合条件的操作记录。','admin-empty'));
    else if (people) content.append(...rows.map(person));
    else content.append(node('p','按本机日期查询，展开操作查看对象、身份、版本和操作说明。'),table(['时间','操作人','操作 / 详情','摘要或说明'],rows.map(auditRow)));
    const prev=button('上一页',()=>{page--;reload();}); prev.disabled=!page;
    const next=button('下一页',()=>{if(!people)cursors[page+1]=rows.at(-1).id;page++;reload();});next.disabled=items.length<=30;
    content.append(box('pager',prev,node('span',`第 ${page+1} 页`),next));
  }
  reload=async message=>{
    const serial=++generation;
    const status=node('p','正在读取…');status.role='status';root.replaceChildren(status);
    if (message) {
      const success=node('p',message,'admin-success'); success.role='status'; root.prepend(success);
    }
    const content=box('card');
    try {
      if (section!=='audit') units=await read('units');
      if (serial!==generation) return;
      if (section==='units') root.append(organization());
      else {
        root.append(content);
        if (section==='rules') {
          if(!units.length) content.append(node('p','请先新建部门，再按部门发布核准规则。'));
          else {
            if (!units.some(d=>d.code===activeDept)) activeDept=units[0].code;
            const dept=field(content,'选择部门','department',{choices:departmentChoices(),value:activeDept});
            dept.onchange=()=>{activeDept=dept.value;if(ruleDepartment) ruleDepartment.current=activeDept;reload();};
            const [policies]=await read('rules',{department:activeDept});
            if (serial!==generation) return;
            ruleDesk({content,dept:activeDept,policies,scoped,node,button,edit,field,detail,box,line,facts,tag,time,read,canManage});
          }
        } else await list(content,serial);
      }
      status.remove();
    } catch (error) {
      if (serial!==generation) return;
      status.role='alert'; status.className='error'; status.textContent=error.message;status.append(' ',button('重新加载',()=>reload()));
    }
  };
  return name=>{
    section=name; query={};page=0;cursors=[];generation++;
    root.querySelector('dialog[open]')?.close();
    root.replaceChildren();root.hidden=name===null;
    if (!root.hidden) reload();
  };
}
