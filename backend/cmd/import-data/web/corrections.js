let active;

function el(tag, text, cls) {
  const item = document.createElement(tag);
  if (text !== undefined) item.textContent = text;
  if (cls) item.className = cls;
  return item;
}

function button(text, click) {
  const item = el('button', text);
  item.type = 'button';
  item.onclick = click;
  return item;
}

function label(text, control) {
  const item = el('label', text);
  item.append(control);
  return item;
}

function pair(name, value) {
  return [el('dt', name), el('dd', value || '（空）')];
}

// Programmatic lock must not refresh sensitive records or keep detached
// controls alive in the page while a request is in flight.
export function closeCorrection() {
  if (!active) return;
  const dialog = active;
  active = undefined;
  dialog.close();
  dialog.replaceChildren();
  dialog.remove();
}

export function openCorrection({request, batchId, sheet, key, onClose}) {
  closeCorrection();
  const dialog = active = el('dialog', undefined, 'correction');
  const heading = el('h2', '导入更正与历史');
  heading.id = 'correction-title';
  dialog.setAttribute('aria-labelledby', heading.id);
  const bar = el('div', undefined, 'correction-bar');
  const close = button('关闭', () => {
    closeCorrection();
    onClose?.();
  });
  dialog.oncancel = event => {
    event.preventDefault();
    close.click();
  };
  bar.append(heading, close);
  const status = el('p', '正在读取更正记录…', 'correction-status');
  status.setAttribute('role', 'status');
  status.tabIndex = -1;
  const body = el('div');
  dialog.append(bar, status, body);
  document.body.append(dialog);
  dialog.showModal();

  const route = `corrections/${encodeURIComponent(batchId)}`;
  const params = new URLSearchParams({sheet, key});
  async function fetchJSON(path, data) {
    const payload = data && new Blob([JSON.stringify(data)], {type:'application/json'});
    const response = await request(route + path, payload);
    const result = await response.json();
    if (result.error) throw Error(result.error);
    return result;
  }
  function announce(text, failed = false) {
    status.textContent = text;
    status.classList.toggle('error', failed);
    if (text) status.focus();
  }
  function history(row) {
    const section = el('section');
    section.append(el('h3', `更正记录（${row.revision}）`));
    const list = el('div');
    const more = button('查看更早记录', async () => {
      more.disabled = true;
      try {
        const page = await fetchJSON(`?${params}&before=${before}`);
        if (active === dialog) append(page.history);
      } catch (error) {
        if (active === dialog) announce(error.message, true);
      } finally { more.disabled = false; }
    });
    let before;
    function append(events) {
      for (const entry of events || []) {
        const details = el('details');
        const at = new Date(entry.at).toLocaleString('zh-CN', {hour12:false});
        details.append(el('summary', `第 ${entry.revision} 次 · ${entry.field} · ${entry.operator} · ${at}`));
        const diff = el('dl');
        diff.append(...pair('更正前', entry.before), ...pair('更正后', entry.after), ...pair('更正理由', entry.reason));
        details.append(diff);
        list.append(details);
        before = entry.revision;
      }
      more.hidden = !before || before <= 1;
    }
    append(row.history);
    if (!row.revision) list.append(el('p', '暂无更正记录。'));
    section.append(list, more);
    return section;
  }
  function editor(row) {
    const form = el('form');
    form.autocomplete = 'off';
    const inputs = el('fieldset');
    const select = el('select');
    for (const field of row.fields) select.append(new Option(field.name, field.name));
    const values = el('dl');
    const value = el('textarea');
    const valueLabel = label('', value);
    const operator = el('input');
    operator.required = true;
    operator.maxLength = 128;
    const reason = el('textarea');
    reason.required = true;
    reason.maxLength = 1024;
    reason.placeholder = '请说明错误原因、复核情况及依据，不要填写口令。';
    const columns = el('div', undefined, 'correction-columns');
    columns.append(label('更正字段', select), label('经办人', operator));
    inputs.append(columns, values, valueLabel, label('更正理由及核验依据', reason));
    const review = el('section');
    review.hidden = true;
    const actions = el('div', undefined, 'correction-buttons');
    const submit = el('button', '核对更正', 'primary');
    submit.type = 'submit';
    let preview, before;
    function edit() {
      preview = undefined;
      review.hidden = back.hidden = true;
      inputs.hidden = inputs.disabled = false;
      submit.textContent = '核对更正';
    }
    const back = button('返回修改', () => {
      edit();
      announce('');
      value.focus();
    });
    back.hidden = true;
    actions.append(back, submit);
    form.append(inputs, review, actions);
    function pick() {
      const field = row.fields[select.selectedIndex];
      const original = row.original[field.name] ?? '';
      before = row.corrected[field.name] ?? original;
      values.replaceChildren(...pair('导入原值', original), ...pair('更正前', before));
      value.required = field.required;
      value.maxLength = field.limit;
      value.rows = field.limit > 512 ? 3 : 1;
      value.placeholder = field.kind === 'date' ? 'YYYY-MM-DD' : field.kind === 'money' ? '非负金额，最多 4 位小数' : '';
      value.value = before;
      valueLabel.replaceChildren(`更正后（${field.required ? '必填' : '可清空'}，最多 ${field.limit} 字）`, value);
    }
    select.onchange = pick;
    pick();
    form.onsubmit = async event => {
      event.preventDefault();
      if (submit.disabled) return;
      const committing = !!preview;
      const data = preview ?? {
        sheet, key, department:row.department, revision:row.revision, field:select.value,
        before, after:value.value, operator:operator.value, reason:reason.value
      };
      inputs.disabled = submit.disabled = back.disabled = true;
      close.disabled = committing;
      announce(committing ? '正在提交更正，请勿关闭页面…' : '正在校验原值和业务范围…');
      try {
        const result = await fetchJSON(committing ? '/commit' : '/preview', data);
        if (active !== dialog) return;
        if (committing) {
          body.replaceChildren();
          await load(`已完成第 ${result.revision} 次更正。原始记录和附件已保留。`);
          return;
        }
        preview = result;
        const diff = el('dl');
        diff.append(...pair('更正字段', result.field), ...pair('更正前', result.before), ...pair('更正后', result.after),
          ...pair('经办人', result.operator), ...pair('更正理由', result.reason));
        review.replaceChildren(el('h3', '请核对更正内容'), diff,
          el('p', row.archived ? '确认后仅更新核对留档视图，不写入业务系统。' : '确认后将更新实际业务数据，并记录更正历史。'));
        inputs.hidden = true;
        review.hidden = back.hidden = false;
        submit.textContent = '确认更正';
        announce('校验通过。请核对前后差异，15 分钟内确认。');
      } catch (error) {
        if (active === dialog) {
          if (committing) edit();
          announce(error.message + (committing ? ' 请先重新打开记录查看历史，避免重复提交。' : ''), true);
        }
      } finally {
        inputs.disabled = !!preview;
        close.disabled = submit.disabled = back.disabled = false;
      }
    };
    return form;
  }
  async function load(message = '') {
    try {
      const row = await fetchJSON('?' + params);
      if (active !== dialog) return;
      const location = el('section', undefined, 'correction-location');
      location.append(el('b', `${row.department} · ${row.book} ${row.sheet} · 第 ${row.line} 行 · ${row.key}`),
        el('p', `批次 ${batchId} · ${row.archived ? '核对留档' : '业务写入'}`), el('p', row.guide));
      body.replaceChildren(location);
      if (row.fields?.length) body.append(editor(row));
      else body.append(el('p', '本记录只读，不能直接更正。'));
      body.append(history(row));
      announce(message);
    } catch (error) {
      if (active === dialog) announce(message + error.message, true);
    }
  }
  return load();
}
