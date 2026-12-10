'use strict';

const byId = id => document.getElementById(id);
const escapeText = value => String(value ?? '').replace(/[&<>"']/g, char =>
  ({'&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'})[char]);
const statuses = {todo: 'To do', doing: 'In progress', done: 'Done'};
const all = {id: 'all', name: 'All tasks', query: '', status: '', source: '', tag: '', layout: 'table'};
const scenario = byId('scenario');
const main = byId('main');
const dialog = byId('schedules');

let data, views, sessions, active, viewId, connectionId, fromConnection, nowDetail, recovery, scheduleId;
let setup;

function reset() {
  data = structuredClone(fixture);
  views = [all, ...data.views].map(view => ({...view}));
  sessions = Object.fromEntries(views.map(view => [view.id, {
    ...view, page: 1, selected: null, detail: false, scroll: 0, completed: null, feedback: ''
  }]));
  active = 'tasks';
  setup = null;
  viewId = 'all';
  connectionId = null;
  fromConnection = false;
  nowDetail = null;
  recovery = '';
  if (scenario.value === 'first-run') {
    data.sources = [];
    data.tasks = [];
    data.changes = [];
  }
  if (scenario.value === 'last-task') {
    const example = data.scenarios.find(item => item.id === scenario.value);
    data.tasks = data.tasks.filter(task => task.id === example.taskId);
    sessions.all.status = 'todo';
  }
  render();
}

const current = () => sessions[viewId];
const sourceOf = task => data.sources.find(source => source.id === task.source);
const taskById = id => data.tasks.find(task => task.id === id);
const viewKeys = ['query', 'status', 'source', 'tag', 'layout'];
const isDraft = view => view.id !== 'all' &&
  viewKeys.some(key => view[key] !== views.find(saved => saved.id === view.id)[key]);
const button = (label, action, value = '', attributes = '') =>
  `<button type="button" data-action="${action}" data-value="${escapeText(value)}" ${attributes}>${escapeText(label)}</button>`;
const status = value => `<span class="status ${value}">${statuses[value]}</span>`;
const options = (choices, value) => choices.map(([id, label]) =>
  `<option value="${escapeText(id)}" ${id === value ? 'selected' : ''}>${escapeText(label)}</option>`).join('');
const taskIdentity = task => {
  const source = sourceOf(task);
  return source.kind === 'GitHub' ? `${source.name} #${task.reference}` : source.name;
};

function taskRows(task, view, board = false) {
  const source = sourceOf(task);
  return `<button type="button" class="task ${board ? '' : 'row'}" data-action="task" data-value="${task.id}" aria-pressed="${view.selected === task.id}">
    <span class="task-title">${escapeText(task.title)}</span>
    ${board ? '' : status(task.status)}
    <span class="source">${escapeText(taskIdentity(task))}<small>${source.kind}${source.health === 'error' ? ' · Last synced' : ''}</small></span>
    ${board ? '' : `<span class="due">${escapeText(task.due || '—')}</span>`}
  </button>`;
}

function renderResults() {
  const view = current();
  const matches = data.tasks.filter(task =>
    task.title.toLowerCase().includes(view.query.trim().toLowerCase()) &&
    (!view.status || task.status === view.status) &&
    (!view.source || task.source === view.source) &&
    (!view.tag || task.tags.includes(view.tag)));
  const pages = Math.max(1, Math.ceil(matches.length / data.pageSize));
  view.page = Math.min(view.page, pages);
  const start = (view.page - 1) * data.pageSize;
  const page = matches.slice(start, start + data.pageSize);
  const list = byId('list');
  if (!page.length) {
    list.innerHTML = `<div class="empty"><h2>${data.sources.length ? 'No matching tasks' : 'No tasks yet'}</h2>
      <p>${data.sources.length ? 'Try a different search or filter.' : 'Tasks appear after a connection syncs.'}</p>
      ${data.sources.length ? button('Clear filters', 'clear') : button('Add connection', 'add-connection', '', 'class="primary"')}</div>`;
  } else if (view.layout === 'board') {
    list.innerHTML = `<div class="board">${Object.entries(statuses).map(([key, label]) => {
      const cards = page.filter(task => task.status === key);
      return `<section class="lane"><h3>${label} <small>${cards.length}</small></h3>
        ${cards.map(task => taskRows(task, view, true)).join('') || '<small>No tasks on this page</small>'}</section>`;
    }).join('')}</div>`;
  } else {
    list.innerHTML = `<div class="row column-head"><span>Title</span><span>Status</span><span>Source</span><span class="due">Due</span></div>
      ${page.map(task => taskRows(task, view)).join('')}`;
  }
  list.scrollTop = view.scroll;
  byId('pager').innerHTML = `<span>${matches.length ? `${start + 1}–${start + page.length} of ${matches.length}` : '0 tasks'}</span>
    <div class="actions">${button('‹', 'page', '-1', `aria-label="Previous page" ${view.page === 1 ? 'disabled' : ''}`)}
    <span>Page ${view.page} of ${pages}</span>${button('›', 'page', '1', `aria-label="Next page" ${view.page === pages ? 'disabled' : ''}`)}</div>`;
  renderDraft();
}

function renderDraft() {
  const view = current();
  byId('draft').innerHTML = isDraft(view) ? `<small>Unsaved changes</small>
    ${button('Save', 'save', '', 'class="primary"')}${button('Discard', 'discard')}` : '';
}

function taskDetail(task, view, closeLabel, mode) {
  const source = sourceOf(task);
  return `<div class="detail">
    ${button(closeLabel, 'close-task', '', `data-detail-close="${mode}"`)}
    <h2>${escapeText(task.title)}</h2>
    ${status(task.status)}
    <p>${escapeText(task.body)}</p>
    <dl><dt>Source</dt><dd>${escapeText(taskIdentity(task))} · ${source.kind}</dd>
      <dt>Access</dt><dd>${source.writable ? 'Read &amp; write' : 'Read-only'}</dd>
      ${source.kind === 'Obsidian' ? `<dt>Note</dt><dd>${escapeText(task.reference)}</dd>` : ''}
      ${task.due ? `<dt>Due</dt><dd>${escapeText(task.due)}</dd>` : ''}
      ${task.tags.length ? `<dt>Labels</dt><dd>${escapeText(task.tags.join(', '))}</dd>` : ''}
    </dl>
    <div class="actions">
      ${source.writable ? button(task.status === 'done' ? 'Reopen task' : 'Complete task', 'complete', task.id, 'class="primary"') : ''}
      ${source.kind !== 'Local' ? button(`Open in ${source.kind}`, 'original', task.id) : ''}
    </div>
    ${view.feedback ? `<p class="muted" role="status">${escapeText(view.feedback)}</p>` : ''}
  </div>`;
}

function renderTasks() {
  const view = current();
  const problem = data.sources.find(source => source.health === 'error');
  const selected = view.detail && taskById(view.selected);
  main.classList.toggle('has-detail', Boolean(selected));
  main.innerHTML = `<section class="collection" aria-labelledby="view-heading"><header>
    <div class="heading"><h1 id="view-heading">${escapeText(view.name)}</h1><div class="draft" id="draft"></div></div>
    <div class="filters">
      <label class="search"><span aria-hidden="true">⌕</span><input id="search" type="search" aria-label="Search tasks" placeholder="Search tasks" value="${escapeText(view.query)}"></label>
      <select id="status" aria-label="Status">${options([['', 'Any status'], ...Object.entries(statuses)], view.status)}</select>
      <select id="source" aria-label="Source">${options([['', 'All sources'], ...data.sources.map(source => [source.id, source.name])], view.source)}</select>
      ${view.id === 'all' ? '' : `<div class="segment" aria-label="View layout">
        ${button('Table', 'layout', 'table', `aria-pressed="${view.layout === 'table'}"`)}
        ${button('Board', 'layout', 'board', `aria-pressed="${view.layout === 'board'}"`)}</div>`}
    </div>
    ${problem ? `<div class="notice"><span><strong>${escapeText(problem.name)}</strong> couldn’t sync. Showing last synced tasks.</span>
      ${button('View connection', 'failed', problem.id)}</div>` : ''}
    ${recovery ? `<div class="result" role="status">${escapeText(recovery)}</div>` : ''}
    ${view.completed ? `<div class="result" role="status"><span>Completed · ${escapeText(taskById(view.completed).title)}</span>
      ${button('View completed task', 'task', view.completed)}</div>` : ''}
  </header><div class="list" id="list" aria-label="Task results"></div><footer class="pager" id="pager"></footer></section>
  ${selected ? `<aside class="inspector" aria-label="Task inspector">${taskDetail(selected, view, 'Close Inspector', 'wide')}</aside>
    <section class="page compact-detail" aria-label="Task detail">${taskDetail(selected, view, `‹ ${view.name}`, 'compact')}</section>` : ''}`;
  renderResults();
  byId('list').addEventListener('scroll', event => {
    if (event.target.clientHeight) view.scroll = event.target.scrollTop;
  });
}

function renderConnections() {
  const target = data.sources.find(source => source.id === connectionId);
  main.innerHTML = `<section class="page">
    ${fromConnection ? button(`‹ ${current().name}`, 'return-connection', '', 'class="back"') : ''}
    <h1>Connections</h1>
    ${data.sources.length ? `<div class="card-list">${data.sources.map(source => `
      <button class="card" data-action="connection" data-value="${source.id}" aria-pressed="${source.id === connectionId}">
        <strong>${escapeText(source.name)}</strong>
        <small>${source.kind} · ${source.health === 'error' ? 'Sync failed' : 'Up to date'} · ${source.writable ? 'Read &amp; write' : 'Read-only'}</small>
      </button>`).join('')}</div>` : `<p class="muted">No connections configured.</p>
      <div class="card-list">${button('Add connection', 'add-connection', '', 'class="primary"')}</div>`}
    ${target ? `<section class="connection-detail" tabindex="-1">
      <h2>${escapeText(target.name)}</h2>
      <p class="muted">${escapeText(target.scope)}</p>
      <p>Last successful sync · ${escapeText(target.lastSync)}</p>
      ${target.health === 'error' ? `<p>${escapeText(target.error)} Previously synced tasks are still available.</p>
        <div class="actions">${button('Retry sync', 'recover', target.id, 'class="primary"')}</div>` :
        target.recovered ? '<p role="status">Sync succeeded · Simulated just now</p>' : ''}
    </section>` : ''}
  </section>`;
}

function renderSetup() {
  const source = data.firstRun.source;
  const backLabel = setup.origin === 'tasks' ? current().name : 'Connections';
  const running = setup.phase === 'syncing';
  const imported = setup.phase === 'complete';
  main.innerHTML = `<section class="page">
    ${button(`‹ ${backLabel}`, 'close-setup', '', 'class="back"')}
    <h1 tabindex="-1">Add connection</h1>
    ${running || imported ? `<div class="connection-detail">
      <h2>${escapeText(source.name)}</h2>
      <p class="muted">${source.kind} · ${escapeText(source.scope)}</p>
      ${running ? '<p role="status">Syncing Obsidian tasks…</p><progress aria-label="Syncing Obsidian tasks"></progress>' :
        `<p role="status" tabindex="-1">Sync complete · ${data.firstRun.tasks.length} tasks imported</p>
        <div class="actions">${button('View tasks', 'show-imported', '', 'class="primary"')}</div>`}
      </div>` : `<div class="card-list">
      <button class="card" data-action="import-obsidian">
        <strong>Obsidian</strong>
        <small>${escapeText(source.name)} · ${escapeText(source.scope)} · Read-only</small>
      </button></div>`}
  </section>`;
}

function importObsidian() {
  const pending = setup;
  pending.phase = 'syncing';
  render();
  main.querySelector('h1').focus();
  window.setTimeout(() => {
    if (setup !== pending) return;
    data.sources.push(data.firstRun.source);
    data.tasks.push(...data.firstRun.tasks);
    setup.phase = 'complete';
    render();
    main.querySelector('[role="status"]').focus();
  }, 1100);
}

function closeSetup() {
  const completed = setup.phase === 'complete';
  setup = null;
  render();
  if (completed) {
    (active === 'tasks' ? byId('search') : main.querySelector('[data-action="connection"]')).focus();
  } else {
    focusAction('add-connection', '');
  }
}

function renderNow() {
  const change = data.changes.find(item => item.id === nowDetail);
  if (change) {
    main.innerHTML = `<section class="page">${button('‹ Now', 'close-now', '', 'class="back"')}
      <div class="detail"><small>GitHub · ${escapeText(change.repo)} #${change.number}</small>
      <h2>${escapeText(change.title)}</h2><p>${escapeText(change.reason)}</p>
      ${button('Open in GitHub', 'open-pr', change.id)}
      <p class="muted" id="pr-feedback" role="status"></p></div></section>`;
    return;
  }
  main.innerHTML = `<section class="page"><h1>Now</h1><h2>GitHub pull requests</h2>
    ${data.changes.length ? `<div class="card-list">${data.changes.map(item => `
      <button class="card" data-action="pr" data-value="${item.id}">
      <small>GitHub · ${escapeText(item.repo)} #${item.number}</small>
      <strong>${escapeText(item.title)}</strong><small>${escapeText(item.reason)}</small></button>`).join('')}</div>` :
      '<p class="muted">No pull requests to show. Connect a GitHub repository to see updates here.</p>'}</section>`;
}

function render() {
  const sidebar = byId('sidebar');
  const nav = (label, icon, action, value, selected) =>
    `<button data-action="${action}" data-value="${value}" ${selected ? 'aria-current="page"' : ''}><span class="icon" aria-hidden="true">${icon}</span>${label}</button>`;
  sidebar.innerHTML = nav('Now', '◷', 'nav', 'now', active === 'now') +
    '<div class="label">Tasks</div>' +
    views.map(view => nav(escapeText(view.name), view.id === 'all' ? '☷' : '◇',
      'view', view.id, active === 'tasks' && view.id === viewId)).join('') +
    '<div class="other">' + nav('Connections', '⇄', 'nav', 'connections', active === 'connections') +
    nav('Scheduled tasks', '▣', 'schedule', '', false) + '</div>';
  byId('path').textContent = active === 'tasks' ? `/ Tasks / ${current().name}` :
    active === 'connections' ? '/ Connections' : '/ Now';
  main.className = '';
  if (setup) {
    byId('path').textContent += ' / Add connection';
    renderSetup();
  } else if (active === 'tasks') renderTasks();
  else if (active === 'connections') renderConnections();
  else if (active === 'now') renderNow();
}

function renderSchedule() {
  const selected = data.schedules.find(item => item.id === scheduleId);
  dialog.innerHTML = `<div class="heading"><h2 id="scheduled-title">Scheduled tasks</h2>${button('Close', 'close-schedule')}</div>
    <div class="card-list">${data.schedules.map(item => `
      <button class="card" data-action="schedule-item" data-value="${item.id}" aria-pressed="${item.id === scheduleId}">
      <strong>${escapeText(item.name)}</strong><small>${escapeText(item.cadence)} · ${escapeText(item.latest)}</small></button>`).join('')}</div>
    ${selected ? `<h3>${escapeText(selected.name)}</h3><p>${escapeText(selected.output || 'This schedule is paused.')}</p>` : ''}`;
}

function focusAction(action, value) {
  document.querySelector(`[data-action="${action}"][data-value="${CSS.escape(value)}"]`)?.focus();
}

function focusDetail() {
  [...main.querySelectorAll('[data-detail-close]')].find(control => control.offsetWidth)?.focus();
}

function closeTask() {
  const view = current();
  view.detail = false;
  view.feedback = '';
  render();
  if (main.querySelector(`[data-action="task"][data-value="${CSS.escape(view.selected)}"]`)) {
    focusAction('task', view.selected);
  } else {
    byId('search').focus();
  }
}

scenario.innerHTML = options(fixture.scenarios.map(item => [item.id, item.label]), 'workspace');
scenario.addEventListener('change', reset);
byId('width').addEventListener('change', event => {
  byId('window').style.setProperty('--preview-width', event.target.value ? `${event.target.value}px` : '1280px');
});

main.addEventListener('input', event => {
  const key = {search: 'query', status: 'status', source: 'source'}[event.target.id];
  if (!key) return;
  const view = current();
  Object.assign(view, {[key]: event.target.value, page: 1, scroll: 0, selected: null, detail: false, completed: null});
  main.classList.remove('has-detail');
  main.querySelectorAll('.inspector, .compact-detail').forEach(element => element.remove());
  main.querySelector('.result:has([data-action="task"])')?.remove();
  renderResults();
});

document.addEventListener('click', event => {
  const control = event.target.closest('button[data-action]');
  if (!control) return;
  const {action, value} = control.dataset;
  const view = current();
  switch (action) {
    case 'nav':
      setup = null;
      active = value;
      fromConnection = false;
      if (value === 'now') nowDetail = null;
      render();
      focusAction(action, value);
      break;
    case 'view':
      setup = null;
      active = 'tasks';
      fromConnection = false;
      viewId = value;
      render();
      focusAction(action, value);
      break;
    case 'page':
      view.page += Number(value);
      view.scroll = 0;
      renderResults();
      if (byId('pager').querySelector(`[data-value="${value}"]:not(:disabled)`)) focusAction(action, value);
      else byId('pager').querySelector('button:not(:disabled)')?.focus();
      break;
    case 'task':
      view.selected = value;
      view.detail = true;
      view.feedback = '';
      render();
      focusDetail();
      break;
    case 'close-task':
      closeTask();
      break;
    case 'layout':
      Object.assign(view, {layout: value, page: 1, scroll: 0});
      render();
      focusAction(action, value);
      break;
    case 'save':
      Object.assign(views.find(saved => saved.id === view.id), Object.fromEntries(viewKeys.map(key => [key, view[key]])));
      renderDraft();
      byId('announcement').textContent = `${view.name} saved.`;
      byId('search').focus();
      break;
    case 'discard': {
      const saved = views.find(item => item.id === view.id);
      Object.assign(view, saved, {page: 1, scroll: 0, detail: false, selected: null, completed: null});
      render();
      byId('search').focus();
      break;
    }
    case 'clear':
      Object.assign(view, {query: '', status: '', source: '', tag: '', page: 1, scroll: 0, completed: null});
      render();
      byId('search').focus();
      break;
    case 'original': {
      const task = taskById(value);
      view.feedback = `Preview · Would open ${sourceOf(task).kind === 'Obsidian' ? task.reference : taskIdentity(task)} in ${sourceOf(task).kind}.`;
      render();
      [...main.querySelectorAll('[data-action="original"]')].find(item => item.offsetWidth)?.focus();
      break;
    }
    case 'complete': {
      const task = taskById(value);
      if (!sourceOf(task).writable) break;
      task.status = task.status === 'done' ? 'todo' : 'done';
      view.completed = task.status === 'done' ? value : null;
      closeTask();
      break;
    }
    case 'add-connection':
      setup = {origin: active, phase: 'choose'};
      render();
      main.querySelector('h1').focus();
      break;
    case 'import-obsidian':
      importObsidian();
      break;
    case 'close-setup':
      closeSetup();
      break;
    case 'show-imported':
      setup = null;
      active = 'tasks';
      viewId = 'all';
      render();
      byId('search').focus();
      break;
    case 'failed':
      fromConnection = true;
      connectionId = value;
      active = 'connections';
      render();
      main.querySelector('.connection-detail').focus();
      break;
    case 'connection':
      connectionId = value;
      render();
      focusAction(action, value);
      break;
    case 'recover': {
      const source = data.sources.find(item => item.id === value);
      Object.assign(source, {health: 'ok', lastSync: 'Just now', recovered: true});
      recovery = `${source.name} synced successfully.`;
      render();
      main.querySelector('.connection-detail').focus();
      break;
    }
    case 'return-connection':
      active = 'tasks';
      fromConnection = false;
      render();
      if (main.querySelector('[data-action="failed"]')) main.querySelector('[data-action="failed"]').focus();
      else byId('search').focus();
      break;
    case 'pr':
      nowDetail = value;
      render();
      focusAction('close-now', '');
      break;
    case 'close-now': {
      const previous = nowDetail;
      nowDetail = null;
      render();
      focusAction('pr', previous);
      break;
    }
    case 'open-pr': {
      const pr = data.changes.find(item => item.id === value);
      byId('pr-feedback').textContent = `Preview · Would open ${pr.repo} #${pr.number} in GitHub.`;
      break;
    }
    case 'schedule':
      scheduleId = null;
      renderSchedule();
      dialog.showModal();
      break;
    case 'schedule-item':
      scheduleId = value;
      renderSchedule();
      focusAction(action, value);
      break;
    case 'close-schedule':
      dialog.close();
      break;
  }
});

dialog.addEventListener('close', () => focusAction('schedule', ''));
document.addEventListener('keydown', event => {
  if (event.key !== 'Escape' || dialog.open || event.target.matches('input, select') && event.target.value) return;
  if (setup) {
    event.preventDefault();
    closeSetup();
    return;
  }
  const closeAction = active === 'connections' && fromConnection ? 'return-connection' :
    active === 'now' && nowDetail ? 'close-now' : null;
  if (active === 'tasks' && current().detail) {
    event.preventDefault();
    closeTask();
  } else if (closeAction) {
    event.preventDefault();
    main.querySelector(`[data-action="${closeAction}"]`).click();
  }
});

reset();
