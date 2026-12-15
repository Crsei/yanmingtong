import { createAdmin } from './admin.js';
import { openCorrection, closeCorrection } from './corrections.js';
const $ = id => document.getElementById(id);
const node = (tag, text, className) => {
  const el = document.createElement(tag);
  if (text !== undefined) el.textContent = text;
  if (className) el.className = className;
  return el;
};
const makeButton = (label, action) => {
  const button = node('button', label);
  button.type = 'button';
  button.onclick = action;
  return button;
};
let token = location.hash.slice(1);
// Do not put the process credential in any request URL or browser storage.
history.replaceState(null, '', '/');
let preview, current, offset = 0, sequence = 0;
const form = $('source');
function lock() {
  token = '';
  closeCorrection();
  $('desk').hidden = true;
  location.replace('/');
}
$('lock').onclick = lock;
async function request(route, body) {
  const response = await fetch('/private/' + route, {
    method: body ? 'POST' : 'GET', headers: {Authorization: 'Bearer ' + token,
      ...(typeof body === 'string' ? {'Content-Type':'application/json'} : {})},
    credentials: 'omit', body, cache: 'no-store', mode: 'same-origin', redirect: 'error'
  });
  if (response.status === 401) {
    if (!$('desk').hidden) lock();
    throw Error('口令不可用，请使用当前终端提供的入口。');
  }
  if (!response.ok) {
    const detail = response.headers.get('content-type')?.includes('application/json') && await response.json();
    throw Error(detail?.error || '请求失败，请检查本机管理服务。');
  }
  return response;
}
async function login() {
  if (token) {
    try {
      await request('access');
      $('gate').hidden = true;
      $('desk').hidden = $('lock').hidden = false;
      return;
    } catch (error) { $('loginError').textContent = error.message; }
  }
  $('gate').hidden = false;
}
$('login').onsubmit = event => {
  event.preventDefault(); token = $('key').value.trim(); $('key').value = ''; login();
};
login();

for (const [role, label] of Object.entries({academic:'教务', finance:'财务'})) {
  const field = node('label', label + '身份号');
  const input = node('input'); input.name = role; input.placeholder = '未指定';
  field.append(input); $('roles').append(field);
}
function table(labels, rows) {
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
function stats(info) {
  const block = node('div', undefined, 'stats');
  for (const [label, count] of [['业务写入',info.created],['核对留档',info.archived],['相同跳过',info.skipped]]) {
    const item = node('div', label); item.append(node('b',count)); block.append(item);
  }
  return block;
}
function invalidate() {
  preview = null; $('department').value = ''; $('commit').disabled = true;
  $('status').hidden = $('report').hidden = $('confirm').hidden = true;
  $('result').replaceChildren();
}
form.oninput = invalidate;
$('files').onchange = () => {
  invalidate();
  const files = [...$('files').files];
  $('selection').textContent = files.length ? `已选 ${files.length} 个文件，点击重新选择` : '点击选择文件，或拖到这里';
  $('filenames').textContent = files.map(f => f.name).join('、');
};
$('drop').ondragover = () => $('drop').classList.add('active');
$('drop').ondragleave = $('drop').ondrop = () => $('drop').classList.remove('active');
function status(message, tone = '') {
  const el = $('status'); el.textContent = message; el.hidden = false; el.className = tone;
  el.focus({preventScroll:true}); el.scrollIntoView({block:'nearest'});
}
function display(data, commit) {
  const out = $('result');
  if (data.error) return status(data.error, 'error');
  $('report').hidden = false;
  if (data.issues?.length) {
    out.append(node('h2','需要修改的内容'), table(['文件 / 分册','工作表','行','字段','原因'],
      data.issues.map(x => [x.book, x.sheet || '—', x.row || '—', x.field || '—', x.message])));
    return status('校验未通过，整批未写入。请修改原文件后重新选择、预检。', 'error');
  }
  out.append(node('h2',`${data.department} · 共 ${data.total} 行`), stats(data),
    table(['分册','工作表','业务写入','核对留档','相同跳过'],
      data.sheets.map(x => [x.book, x.sheet, x.created, x.archived, x.skipped])));
  if (data.batchId) {
    out.append(makeButton('查看本批明细', () => showHistory(data.batchId, data.department)));
    status('导入完成，批次号：' + data.batchId, 'success');
  } else if (data.skipped === data.total) {
    status('全部记录已导入过，未创建新批次。', 'success');
  } else if (!commit && data.digest) {
    preview = data;
    $('confirm').hidden = false;
    $('department').placeholder = data.department;
    status('预检通过，尚未写入。请核对下方各表数量，在 15 分钟内确认。','success');
  }
}
async function processBatch(commit) {
  if (commit && (!preview || $('department').value.trim() !== preview.department)) return;
  const fields = new FormData(form);
  if (commit) { fields.set('digest', preview.digest); fields.set('department', preview.department); }
  invalidate();
  if ([...$('files').files].reduce((sum,file) => sum + file.size, 0) > 128 * 1024 * 1024) {
    return status('文件合计超过 128 MiB，请拆分批次。', 'error');
  }
  const fieldset = form.querySelector('fieldset');
  fieldset.disabled = true;
  for (const item of $('sections').children) item.disabled = true;
  status(commit ? '正在确认写入，请勿关闭页面…' : '正在校验表格、附件和业务关联…');
  try {
    const resp = await request(commit ? 'commit' : 'preview', fields);
    display(await resp.json(), commit);
  } catch (error) {
    status(commit ? '无法确认结果，请先查看导入记录，再用原文件重新预检。' : error.message, 'error');
  } finally {
    fieldset.disabled = false;
    for (const item of $('sections').children) item.disabled = false;
  }
}
form.onsubmit = event => { event.preventDefault(); processBatch(false); };
$('department').oninput = () => { $('commit').disabled = !preview || $('department').value.trim() !== preview.department; };
$('confirm').onsubmit = event => { event.preventDefault(); processBatch(true); };

const openAdmin = createAdmin({ request, node, makeButton, table, root: $('admin') });
function tab(name) {
  $('records').hidden = name !== 'history';
  $('importer').hidden = name !== 'start';
  $('sectionTitle').textContent = name === 'start' ? '批量导入' : $(name).textContent;
  for (const item of $('sections').children) item.setAttribute('aria-pressed', String(item.id === name));
  openAdmin(name);
  window.scrollTo(0, 0);
}
function showHistory(id, department) {
  tab('history'); current = id; offset = 0;
  $('back').hidden = !id; $('search').value = '';
  $('search').placeholder = id ? '搜索工作表、编号或原始内容' : '搜索部门编码、审批单号、经办人或批次号';
  $('historyTitle').textContent = id ? department + ' · 批次 ' + id : '导入记录';
  load();
}
for (const item of $('sections').children) item.onclick = () => tab(item.id);
$('history').onclick = $('back').onclick = () => showHistory();
$('query').onsubmit = e => { e.preventDefault(); offset = 0; load(); };
$('prev').onclick = () => { offset -= 50; load(); };
$('next').onclick = () => { offset += 50; load(); };
async function download(id, entry, field) {
  try {
    const query = new URLSearchParams({sheet:entry.sheet,key:entry.key,field});
    const res = await request(`history/${id}/attachment?` + query);
    const link = node('a'); link.href = URL.createObjectURL(await res.blob());
    link.download = entry.data[field].split('/').pop(); link.click();
    setTimeout(() => URL.revokeObjectURL(link.href), 30000);
  } catch (error) { $('lookup').textContent = error.message; }
}
function entryRow(item) {
  const el = node('details');
  const id = current;
  el.append(node('summary', `${item.book} ${item.sheet} · 第 ${item.line} 行 · ${item.key}　${item.archived ? '核对留档' : '业务写入'}`));
  el.append(makeButton('更正与历史', () => openCorrection({ request, batchId:id, sheet:item.sheet, key:item.key, onClose:load })));
  if (item.revision) {
    el.querySelector('summary').append(node('span', `已更正 ${item.revision} 次`, 'admin-tag'));
    const diff = node('dl');
    for (const [k, v] of Object.entries(item.corrected ?? {})) diff.append(node('dt', k), node('dd', v || '已清空'));
    el.append(node('h3','更正后字段'),diff,node('h3','原始填报（保留原件）'));
  }
  for (const values of [item.data, item.meta]) {
    const list = node('dl');
    for (const [name, value] of Object.entries(values)) {
      if (!value) continue;
      const field = node('dd', value);
      if (item.files.includes(name)) field.append(' ', makeButton('下载原件', () => download(id, item, name)));
      list.append(node('dt',name),field);
    }
    el.append(list);
  }
  return el;
}
async function load() {
  const serial = ++sequence;
  $('lookup').textContent = '正在读取…'; $('list').replaceChildren();
  $('prev').disabled = $('next').disabled = true;
  $('page').textContent = `第 ${offset / 50 + 1} 页`;
  try {
    const params = new URLSearchParams({q:$('search').value.trim(), offset});
    const resp = await request('history' + (current ? '/' + current : '') + '?' + params);
    const items = await resp.json();
    if (serial !== sequence) return;
    $('lookup').textContent = items.length ? (current ? '展开查看原始字段及填报信息，跳过的行保留在首次导入批次。' : '') : '没有匹配的记录';
    $('prev').disabled = offset === 0; $('next').disabled = items.length <= 50;
    if (!items.length) return;
    const page = items.slice(0,50);
    if (current) $('list').append(...page.map(entryRow));
    else $('list').append(table(['提交时间','部门','经办人','授权依据','写入 / 留档 / 跳过','操作'],page.map(b => [
      new Date(b.createdAt).toLocaleString('zh-CN'), b.department, b.operator, b.approval,
      [b.created, b.archived, b.skipped].join(' / '), makeButton('查看明细', () => showHistory(b.id,b.department))
    ])));
  } catch (error) { if (serial === sequence) $('lookup').textContent = error.message; }
}
