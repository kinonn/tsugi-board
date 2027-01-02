'use strict';

/* TsugiBoard vanilla-JS frontend. Original implementation.
 * No framework, no bundler, no external assets. All mutations go through REST.
 */

const COLUMNS = [
  { status: 'backlog', key: 'columnBacklog' },
  { status: 'todo', key: 'columnTodo' },
  { status: 'doing', key: 'columnDoing' },
  { status: 'review', key: 'columnReview' },
  { status: 'done', key: 'columnDone' },
  { status: 'closed', key: 'columnClosed' },
];

const QUICK_ADD_STATUSES = new Set(['backlog', 'todo']);

const HIDDEN_PROPS = ['description', 'tags', 'url', 'comments', 'images'];

const DEFAULT_SETTINGS = {
  backlog_enabled: false,
  closed_enabled: false,
  priority_enabled: true,
  hidden_properties: [],
  theme: 'system',
  language: 'en',
  events_retention: 1000,
};

const I18N = {
  en: {
    projects: 'Projects',
    projectMenu: 'Project menu',
    newProject: 'New project',
    projectName: 'Project name',
    create: 'Create',
    cancel: 'Cancel',
    archived: 'Archived',
    archivedBanner: 'This project is archived. Restore it from the sidebar to add or move tasks.',
    settings: 'Settings',
    whatsNew: "What's new",
    about: 'About',
    board: 'Board',
    list: 'List',
    filterPlaceholder: 'Filter (f)…',
    humanOnly: 'Human only',
    showArchived: 'Archived',
    searchTitle: 'Search (/) or Cmd/Ctrl+K',
    search: 'Search',
    newTask: 'New task',
    trustFooter: 'No login. Anyone who can reach this port can read and write the board, including agents over MCP.',
    columnBacklog: 'Backlog',
    columnTodo: 'To do',
    columnDoing: 'Doing',
    columnReview: 'Review',
    columnDone: 'Done',
    columnClosed: 'Closed',
    noProjectsTitle: 'No projects yet',
    noProjectsBody: 'Create a project in the sidebar to start a board.',
    selectProject: 'No project selected',
    errorNoProject: 'Select or create a project first.',
    errorArchivedProject: 'This project is archived. Restore it to add tasks.',
    errorGeneric: 'Something went wrong.',
    taskDeleted: 'Task deleted.',
    taskArchived: 'Task archived.',
    taskRestored: 'Task restored.',
    taskArchivedBanner: 'This task is archived. Restore it to show it on the board again.',
    blocked: 'Blocked',
    releaseClaim: 'Release claim',
    claimReleased: 'Claim released.',
    confirmDeleteTask: 'Delete task "{title}"?',
    confirmDeleteSelected: 'Delete {n} selected task(s)? This cannot be undone.',
    newTaskIn: 'New task in {column}',
    taskTitlePlaceholder: 'Task title…',
    add: 'Add',
    save: 'Save',
    saveClose: 'Save & close',
    close: 'Close',
    delete: 'Delete',
    move: 'Move',
    addTag: 'Add tag…',
    moveTo: 'Move to',
    addTagBulk: 'Tag…',
    deleteSelected: 'Delete selected',
    clearSelection: 'Clear selection',
    selectedCount: '{n} selected',
    expandPanel: 'Expand / restore',
    panelResizeTitle: 'Drag to resize; double-click to reset',
    panelTitle: 'Title',
    status: 'Status',
    description: 'Description',
    descriptionPlaceholder: 'Markdown supported…',
    descriptionPreview: 'Markdown preview',
    tags: 'Tags',
    url: 'URL',
    urlPlaceholder: 'https://…',
    priority: 'Priority',
    priorityUnset: 'Unset (counts as P2)',
    human: 'Human',
    humanHint: 'Agents leave human tasks alone',
    escalated: 'Escalated',
    waitingOn: 'Waiting on',
    waitsOn: 'Waits on',
    waitsOnSearch: 'Search tasks in this project…',
    waitsOnSearchEmpty: 'No matching tasks in this project.',
    waitsOnBlocks: 'Blocks',
    comments: 'Comments',
    commentsShort: 'comments',
    images: 'Images',
    imagesShort: 'images',
    commentPlaceholder: 'Add a comment…',
    addComment: 'Add comment',
    noComments: 'No comments yet.',
    imageHint: 'Paste or drop an image here',
    chooseImage: 'Choose image',
    moveToProject: 'Move to project',
    chooseProject: 'Choose project…',
    projectsMoved: 'Task moved.',
    commentAdded: 'Comment added.',
    imageUploaded: 'Image uploaded.',
    panelLoading: 'Loading task…',
    taskChangedElsewhere: 'This task was updated elsewhere.',
    saved: 'Saved.',
    settingsSaved: 'Settings saved.',
    archive: 'Archive',
    restore: 'Restore',
    projectArchived: 'Project archived.',
    projectRestored: 'Project restored.',
    projectCreated: 'Project created.',
    filterErrorPrefix: 'Filter: ',
    listGroupBy: 'Group by',
    groupNone: 'None',
    groupStatus: 'Status',
    groupPriority: 'Priority',
    listCount: '{n} tasks',
    sortTitle: 'Title',
    sortRef: 'Ref',
    sortProject: 'Project',
    sortStatus: 'Status',
    sortPriority: 'Priority',
    sortTags: 'Tags',
    sortHuman: 'Human',
    sortDuration: 'Duration',
    sortUpdated: 'Updated',
    sortDue: 'Due',
    dueDate: 'Due date',
    dueToday: 'Due today',
    dueOverdue: 'Overdue',
    noTasksList: 'No tasks to show.',
    yes: 'yes',
    no: 'no',
    settingsTitle: 'Settings',
    backToBoard: 'Back to board',
    columnsSection: 'Columns & features',
    backlogToggle: 'Backlog column',
    backlogHint: 'Optional column; agents leave backlog tasks alone.',
    closedToggle: 'Closed column',
    closedHint: 'Finished like done: unblocks dependents and is never taken by agents.',
    priorityToggle: 'Priority feature',
    priorityHint: 'When off, priority is hidden, omitted from payloads, and priority filters match nothing. Stored values are preserved.',
    visibilitySection: 'Property visibility',
    visibilityHint: 'Hidden properties are removed from the UI and withheld from agents over REST and MCP. Data is kept and restored when shown again.',
    hideDescription: 'Hide description',
    hideTags: 'Hide tags',
    hideUrl: 'Hide URL',
    hideComments: 'Hide comments',
    hideImages: 'Hide images',
    errorImagesHidden: 'Images are hidden in settings.',
    appearanceSection: 'Appearance',
    theme: 'Theme',
    themeSystem: 'System',
    themeLight: 'Light',
    themeDark: 'Dark',
    language: 'Language',
    languageEn: 'English',
    languageZh: '中文',
    eventsSection: 'Events',
    eventsRetention: 'Events retention',
    eventsRetentionHint: 'Board setting overrides server config (default 1000).',
    eventsRetentionSave: 'Save retention',
    invalidRetention: 'Retention must be a whole number of at least 1.',
    deferredNote: 'Deferred in this server build: PWA/offline install, OS push notifications, share/join/sync, and self-update.',
    whatsNewSection: "What's new",
    whatsNew1: 'Board and list views with drag-and-drop reorder, multi-select, rubber-band selection, and live long-poll updates.',
    whatsNew2: 'Task panel with safe Markdown preview, tags, waits-on picker, comments, image paste/drop upload, and move-to-project.',
    whatsNew3: 'Settings for columns, priority, property visibility, theme, language, and event retention — shared by every client.',
    whatsNew4: 'Agent surface: eight MCP tools over the same service rules as REST, including keyed claims. Anything hidden in settings is withheld from agents too.',
    whatsNew5: 'New views and task fields: cross-project Home, per-project Overview, due dates, task archive/restore, and keyed claim locking.',
    aboutSection: 'About',
    aboutBody: 'TsugiBoard is a server-first kanban board for humans in a browser and coding agents over MCP. This build is original code.',
    aboutTrust: 'There is no login. Anyone who can reach this port can read and write the board, including agents over MCP. Deploy only on a trusted LAN or Tailscale tailnet.',
    aboutDocs: 'REST API docs (OpenAPI)',
    aboutMCP: 'MCP endpoint',
    aboutDiverged: 'Intentionally not part of this server: share/join/sync between machines, self-update, and opening local files via file:// (those links stay plain links).',
    searchPlaceholder: 'Search all projects…',
    searchHint: 'Type to search across every project.',
    searchEmpty: 'No matching tasks.',
    searchOpening: 'Searching…',
    justNow: 'just now',
    minutesAgo: '{n}m ago',
    hoursAgo: '{n}h ago',
    daysAgo: '{n}d ago',
    takenBy: 'taken by',
    loading: 'Loading…',
    home: 'Home',
    homeNeedsYou: 'Needs you',
    homeInProgress: 'In progress',
    homeBlocked: 'Blocked',
    homeOverdue: 'Overdue',
    homeDueWeek: 'Due this week',
    homeNeedsAttention: 'Needs attention',
    homeUpcoming: 'Upcoming',
    homeOther: 'Other open work',
    homeEmpty: 'Nothing open. Enjoy the quiet.',
    homeEmptyFiltered: 'No open tasks match this filter.',
    overview: 'Overview',
    overviewOpen: 'Open',
    overviewDoing: 'Doing',
    overviewReview: 'Review',
    overviewDoneRecent: 'Done (7d)',
    overviewNeedsHuman: 'Needs human',
    overviewWaiting: 'Waiting',
    overviewRecentlyUpdated: 'Recently updated',
    overviewEmpty: 'No tasks to summarize.',
    overviewEmptyFiltered: 'No tasks match this filter.',
  },
  zh: {
    projects: '项目',
    projectMenu: '项目菜单',
    newProject: '新建项目',
    projectName: '项目名称',
    create: '创建',
    cancel: '取消',
    archived: '已归档',
    archivedBanner: '此项目已归档。请在侧栏恢复后再添加或移动任务。',
    settings: '设置',
    whatsNew: '更新内容',
    about: '关于',
    board: '看板',
    list: '列表',
    filterPlaceholder: '筛选 (f)…',
    humanOnly: '仅人类任务',
    showArchived: '已归档',
    searchTitle: '搜索 (/) 或 Cmd/Ctrl+K',
    search: '搜索',
    newTask: '新任务',
    trustFooter: '无需登录。任何能访问此端口的人都可以读写看板，包括通过 MCP 的代理。',
    columnBacklog: '待整理',
    columnTodo: '待办',
    columnDoing: '进行中',
    columnReview: '待审',
    columnDone: '完成',
    columnClosed: '已关闭',
    noProjectsTitle: '还没有项目',
    noProjectsBody: '在侧栏创建一个项目来开始看板。',
    selectProject: '未选择项目',
    errorNoProject: '请先选择或创建一个项目。',
    errorArchivedProject: '此项目已归档，请先恢复再添加任务。',
    errorGeneric: '出现错误。',
    taskDeleted: '任务已删除。',
    taskArchived: '任务已归档。',
    taskRestored: '任务已恢复。',
    taskArchivedBanner: '此任务已归档。恢复后会重新显示在看板上。',
    blocked: '已阻塞',
    releaseClaim: '释放领取',
    claimReleased: '已释放领取。',
    confirmDeleteTask: '删除任务“{title}”？',
    confirmDeleteSelected: '删除选中的 {n} 个任务？此操作无法撤销。',
    newTaskIn: '在{column}中新建任务',
    taskTitlePlaceholder: '任务标题…',
    add: '添加',
    save: '保存',
    saveClose: '保存并关闭',
    close: '关闭',
    delete: '删除',
    move: '移动',
    addTag: '添加标签…',
    moveTo: '移动到',
    addTagBulk: '标签…',
    deleteSelected: '删除所选',
    clearSelection: '清除选择',
    selectedCount: '已选 {n} 项',
    expandPanel: '展开 / 恢复',
    panelResizeTitle: '拖动调整大小；双击重置',
    panelTitle: '标题',
    status: '状态',
    description: '描述',
    descriptionPlaceholder: '支持 Markdown…',
    descriptionPreview: 'Markdown 预览',
    tags: '标签',
    url: '网址',
    urlPlaceholder: 'https://…',
    priority: '优先级',
    priorityUnset: '未设置（按 P2 计）',
    human: '人类',
    humanHint: '代理不会处理人类任务',
    escalated: '已升级',
    waitingOn: '等待中',
    waitsOn: '等待任务',
    waitsOnSearch: '搜索此项目中的任务…',
    waitsOnSearchEmpty: '此项目中没有匹配的任务。',
    waitsOnBlocks: '阻塞',
    comments: '评论',
    commentsShort: '评论',
    images: '图片',
    imagesShort: '图片',
    commentPlaceholder: '添加评论…',
    addComment: '添加评论',
    noComments: '暂无评论。',
    imageHint: '在此粘贴或拖入图片',
    chooseImage: '选择图片',
    moveToProject: '移动到项目',
    chooseProject: '选择项目…',
    projectsMoved: '任务已移动。',
    commentAdded: '评论已添加。',
    imageUploaded: '图片已上传。',
    panelLoading: '正在加载任务…',
    taskChangedElsewhere: '此任务已在别处更新。',
    saved: '已保存。',
    settingsSaved: '设置已保存。',
    archive: '归档',
    restore: '恢复',
    projectArchived: '项目已归档。',
    projectRestored: '项目已恢复。',
    projectCreated: '项目已创建。',
    filterErrorPrefix: '筛选：',
    listGroupBy: '分组',
    groupNone: '不分组',
    groupStatus: '状态',
    groupPriority: '优先级',
    listCount: '{n} 个任务',
    sortTitle: '标题',
    sortRef: '编号',
    sortProject: '项目',
    sortStatus: '状态',
    sortPriority: '优先级',
    sortTags: '标签',
    sortHuman: '人类',
    sortDuration: '耗时',
    sortUpdated: '更新',
    sortDue: '截止',
    dueDate: '截止日期',
    dueToday: '今天到期',
    dueOverdue: '已逾期',
    noTasksList: '没有可显示的任务。',
    yes: '是',
    no: '否',
    settingsTitle: '设置',
    backToBoard: '返回看板',
    columnsSection: '列与功能',
    backlogToggle: '待整理列',
    backlogHint: '可选列；代理不会处理待整理任务。',
    closedToggle: '已关闭列',
    closedHint: '与完成类似：解除依赖阻塞，代理不会领取。',
    priorityToggle: '优先级功能',
    priorityHint: '关闭后优先级在界面和接口中隐藏，优先级筛选不匹配任何任务，已存值保留。',
    visibilitySection: '属性可见性',
    visibilityHint: '隐藏的属性会从界面移除，并且不会通过 REST 和 MCP 提供给代理。数据仍保留，重新显示即可恢复。',
    hideDescription: '隐藏描述',
    hideTags: '隐藏标签',
    hideUrl: '隐藏网址',
    hideComments: '隐藏评论',
    hideImages: '隐藏图片',
    errorImagesHidden: '图片已在设置中隐藏。',
    appearanceSection: '外观',
    theme: '主题',
    themeSystem: '跟随系统',
    themeLight: '浅色',
    themeDark: '深色',
    language: '语言',
    languageEn: 'English',
    languageZh: '中文',
    eventsSection: '事件',
    eventsRetention: '事件保留数量',
    eventsRetentionHint: '看板设置优先于服务端配置（默认 1000）。',
    eventsRetentionSave: '保存保留数量',
    invalidRetention: '保留数量必须是大于等于 1 的整数。',
    deferredNote: '此服务端版本暂缓提供：PWA/离线安装、系统推送通知、share/join/sync 和自更新。',
    whatsNewSection: '更新内容',
    whatsNew1: '看板和列表视图：拖放排序、多选、框选以及长轮询实时更新。',
    whatsNew2: '任务面板：安全 Markdown 预览、标签、等待任务选择器、评论、图片粘贴/拖放上传以及移动项目。',
    whatsNew3: '设置：列、优先级、属性可见性、主题、语言和事件保留数量，所有客户端共享。',
    whatsNew4: '代理接口：八个 MCP 工具与 REST 使用同一套业务规则，包括带密钥的领取。设置中隐藏的属性同样不会提供给代理。',
    whatsNew5: '新视图与任务字段：跨项目主页、项目概览、截止日期、任务归档/恢复，以及带密钥的领取锁定。',
    aboutSection: '关于',
    aboutBody: 'TsugiBoard 是面向浏览器中的人类和通过 MCP 连接的编程代理的服务端优先看板。本实现为原创净室代码，未使用上游源码或资源。',
    aboutTrust: '没有登录。任何能访问此端口的人都可以读写看板，包括通过 MCP 的代理。请仅在可信 LAN 或 Tailscale 网络部署。',
    aboutDocs: 'REST API 文档（OpenAPI）',
    aboutMCP: 'MCP 端点',
    aboutDiverged: '此服务端不包含：机器间 share/join/sync、自更新，以及通过 file:// 打开本地文件（这些链接仅作为普通链接）。',
    searchPlaceholder: '搜索所有项目…',
    searchHint: '输入以搜索所有项目。',
    searchEmpty: '没有匹配的任务。',
    searchOpening: '搜索中…',
    justNow: '刚刚',
    minutesAgo: '{n} 分钟前',
    hoursAgo: '{n} 小时前',
    daysAgo: '{n} 天前',
    takenBy: '领取者',
    loading: '加载中…',
    home: '主页',
    homeNeedsYou: '需要你',
    homeInProgress: '进行中',
    homeBlocked: '已阻塞',
    homeOverdue: '已逾期',
    homeDueWeek: '本周到期',
    homeNeedsAttention: '需要关注',
    homeUpcoming: '即将到期',
    homeOther: '其他待办',
    homeEmpty: '没有待办任务。',
    homeEmptyFiltered: '没有匹配筛选的待办任务。',
    overview: '概览',
    overviewOpen: '未完成',
    overviewDoing: '进行中',
    overviewReview: '待审',
    overviewDoneRecent: '近7天完成',
    overviewNeedsHuman: '需人工',
    overviewWaiting: '等待中',
    overviewRecentlyUpdated: '最近更新',
    overviewEmpty: '暂无任务可汇总。',
    overviewEmptyFiltered: '没有匹配筛选的任务。',
  },
};

function t(key, vars) {
  const lang = state.settings && state.settings.language === 'zh' ? 'zh' : 'en';
  let text = (I18N[lang] && I18N[lang][key]) || I18N.en[key] || key;
  if (vars && typeof vars === 'object') {
    for (const k of Object.keys(vars)) {
      text = text.split('{' + k + '}').join(String(vars[k]));
    }
  }
  return text;
}

const state = {
  settings: Object.assign({}, DEFAULT_SETTINGS, { hidden_properties: [] }),
  projects: [],
  activeProject: null,
  view: 'board',
  boardTasks: [],
  homeTasks: [],
  overviewTasks: [],
  settingsReturnView: 'board',
  filterQuery: '',
  humanOnly: false,
  archivedOnly: false,
  selectedIds: new Set(),
  selectionAnchor: null,
  quickAdd: null,
  focusQuickAdd: false,
  draggedIds: [],
  dropTarget: null,
  draggingProjectSlug: null,
  projectDrop: null,
  projectMenuOpen: false,
  listSort: { key: 'status', dir: 1 },
  listGroup: 'none',
  panel: {
    open: false,
    ref: null,
    taskId: null,
    detail: null,
    tags: [],
    waits: [],
    uploadedImages: [],
    dirty: false,
    waitSearch: '',
    projectTasks: [],
    loadToken: 0,
    expanded: false,
  },
  search: {
    open: false,
    query: '',
    results: [],
    selected: 0,
    token: 0,
    timer: null,
  },
  eventCursor: null,
  pollingStopped: false,
  pollAbort: null,
};

/* ---- Small utilities ---- */

function $(id) {
  return document.getElementById(id);
}

function delay(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

function escapeHTML(value) {
  return String(value == null ? '' : value).replace(/[&<>"']/g, (ch) => {
    switch (ch) {
      case '&': return '&amp;';
      case '<': return '&lt;';
      case '>': return '&gt;';
      case '"': return '&quot;';
      case "'": return '&#39;';
      default: return ch;
    }
  });
}

function escapeAttr(value) {
  return escapeHTML(value);
}

function normalizeSettings(raw) {
  const out = Object.assign({}, DEFAULT_SETTINGS, { hidden_properties: [] });
  if (raw && typeof raw === 'object') {
    out.backlog_enabled = !!raw.backlog_enabled;
    out.closed_enabled = !!raw.closed_enabled;
    out.priority_enabled = raw.priority_enabled !== false;
    out.hidden_properties = Array.isArray(raw.hidden_properties) ? raw.hidden_properties.slice() : [];
    out.theme = raw.theme === 'light' || raw.theme === 'dark' ? raw.theme : 'system';
    out.language = raw.language === 'zh' ? 'zh' : 'en';
    out.events_retention = Number.isFinite(Number(raw.events_retention)) && Number(raw.events_retention) >= 1 ? Math.floor(Number(raw.events_retention)) : 1000;
  }
  return out;
}

function isHidden(prop) {
  const list = state.settings && Array.isArray(state.settings.hidden_properties) ? state.settings.hidden_properties : [];
  return list.some((p) => String(p).toLowerCase() === prop);
}

function enabledColumns() {
  return COLUMNS.filter((col) => {
    if (col.status === 'backlog') return !!state.settings.backlog_enabled;
    if (col.status === 'closed') return !!state.settings.closed_enabled;
    return true;
  });
}

function statusLabel(status) {
  const col = COLUMNS.find((c) => c.status === status);
  return col ? t(col.key) : String(status || '');
}

function statusOrder(status) {
  const idx = COLUMNS.findIndex((c) => c.status === status);
  return idx === -1 ? 999 : idx;
}

function priorityRank(priority) {
  switch (String(priority || '').toUpperCase()) {
    case 'P0': return 0;
    case 'P1': return 1;
    case 'P2': return 2;
    case 'P3': return 3;
    default: return 2;
  }
}

function effectiveWaits(task) {
  if (!task) return [];
  if (Array.isArray(task.waits_on)) return task.waits_on;
  if (Array.isArray(task.waiting_on)) return task.waiting_on;
  return [];
}

function activeProjectObj() {
  return state.projects.find((p) => p.slug === state.activeProject) || null;
}

function saveActiveProject() {
  try {
    if (state.activeProject) localStorage.setItem('tsugi.activeProject', state.activeProject);
    else localStorage.removeItem('tsugi.activeProject');
  } catch (_) {
    // localStorage unavailable: session-only selection.
  }
}

function ensureActiveProject() {
  const prev = state.activeProject;
  if (prev && state.projects.some((p) => p.slug === prev)) return false;
  let saved = null;
  try {
    saved = localStorage.getItem('tsugi.activeProject');
  } catch (_) {
    saved = null;
  }
  let next = null;
  if (saved && state.projects.some((p) => p.slug === saved)) {
    next = saved;
  }
  if (!next) {
    if (state.view === 'home') {
      state.activeProject = null;
      return prev !== null;
    }
    const open = state.projects.find((p) => !p.archived);
    next = open ? open.slug : (state.projects[0] ? state.projects[0].slug : null);
  }
  state.activeProject = next;
  saveActiveProject();
  return prev !== next;
}

function absoluteTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  if (!Number.isFinite(d.getTime())) return '';
  return d.toLocaleString();
}

function relativeTime(iso) {
  if (!iso) return '';
  const d = new Date(iso);
  const ms = d.getTime();
  if (!Number.isFinite(ms)) return '';
  let diff = Date.now() - ms;
  if (diff < 0) diff = 0;
  if (diff < 45000) return t('justNow');
  const mins = Math.floor(diff / 60000);
  if (mins < 60) return t('minutesAgo', { n: mins });
  const hours = Math.floor(mins / 60);
  if (hours < 24) return t('hoursAgo', { n: hours });
  const days = Math.floor(hours / 24);
  return t('daysAgo', { n: days });
}

function formatDuration(seconds) {
  const total = Number(seconds);
  if (!Number.isFinite(total) || total < 0) return '—';
  let s = Math.floor(total);
  const d = Math.floor(s / 86400); s -= d * 86400;
  const h = Math.floor(s / 3600); s -= h * 3600;
  const m = Math.floor(s / 60); s -= m * 60;
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m`;
  return `${s}s`;
}

function localDateKey(d) {
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function dueBadgeHTML(task) {
  if (!task || !task.due_date) return '';
  const due = String(task.due_date);
  const today = localDateKey(new Date());
  const finished = task.status === 'done' || task.status === 'closed';
  let cls = '';
  let tip = `${t('dueDate')}: ${due}`;
  if (!finished && due < today) {
    cls = ' badge-overdue';
    tip += ` (${t('dueOverdue')})`;
  } else if (!finished && due === today) {
    cls = ' badge-due-today';
    tip += ` (${t('dueToday')})`;
  }
  return `<span class="badge badge-due${cls}" title="${escapeAttr(tip)}">${escapeHTML(due)}</span>`;
}

function relTimeHTML(iso) {
  return `<span class="rel-time" data-at="${escapeAttr(iso || '')}" title="${escapeAttr(absoluteTime(iso))}">${escapeHTML(relativeTime(iso))}</span>`;
}

function updateRelativeTimes() {
  for (const el of document.querySelectorAll('.rel-time[data-at]')) {
    el.textContent = relativeTime(el.dataset.at);
    el.title = absoluteTime(el.dataset.at);
  }
}

/* ---- API ---- */

async function api(path, opts) {
  opts = opts || {};
  const init = {
    method: opts.method || 'GET',
    headers: Object.assign({}, opts.headers || {}),
  };
  if (opts.signal) init.signal = opts.signal;
  if (opts.body !== undefined) {
    if (typeof FormData !== 'undefined' && opts.body instanceof FormData) {
      init.body = opts.body;
    } else {
      init.headers['Content-Type'] = 'application/json';
      init.body = JSON.stringify(opts.body);
    }
  }
  const res = await fetch(path, init);
  const text = await res.text();
  let data = null;
  if (text) {
    try {
      data = JSON.parse(text);
    } catch (_) {
      data = text;
    }
  }
  if (!res.ok) {
    let msg = `HTTP ${res.status}`;
    if (data && typeof data === 'object' && data.error) msg = String(data.error);
    else if (typeof data === 'string' && data.trim()) msg = data.trim();
    const err = new Error(msg);
    err.status = res.status;
    throw err;
  }
  return data;
}

/* ---- Toasts and errors ---- */

function showToast(message, kind) {
  const stack = $('toast-stack');
  if (!stack || !message) return;
  const el = document.createElement('div');
  el.className = 'toast' + (kind === 'error' ? ' toast-error' : kind === 'ok' ? ' toast-ok' : '');
  el.textContent = String(message);
  stack.appendChild(el);
  setTimeout(() => el.remove(), kind === 'error' ? 6500 : 3500);
}

function showFilterError(message) {
  const el = $('filter-error');
  if (!el) return;
  el.textContent = t('filterErrorPrefix') + String(message || '');
  el.classList.remove('hidden');
}

function hideFilterError() {
  const el = $('filter-error');
  if (!el) return;
  el.classList.add('hidden');
  el.textContent = '';
}

function showPanelError(message) {
  const el = $('panel-error');
  if (!el) return;
  el.textContent = String(message || '');
  el.classList.remove('hidden');
}

function hidePanelError() {
  const el = $('panel-error');
  if (!el) return;
  el.classList.add('hidden');
  el.textContent = '';
}

/* ---- Safe minimal Markdown renderer (no raw HTML, no library) ---- */

function safeHref(raw) {
  let url = String(raw == null ? '' : raw).trim();
  if (url.startsWith('<') && url.endsWith('>')) url = url.slice(1, -1).trim();
  if (!url) return null;
  if (/[\u0000-\u001f\u007f]/.test(url)) return null;
  if (url.startsWith('/') && !url.startsWith('//')) return url;
  if (url.startsWith('#')) return url;
  const lower = url.toLowerCase();
  if (lower.startsWith('http://') || lower.startsWith('https://') || lower.startsWith('mailto:') || lower.startsWith('file://')) {
    return url;
  }
  return null;
}

function safeImageSrc(raw) {
  const href = safeHref(raw);
  if (!href) return null;
  const lower = href.toLowerCase();
  if (lower.startsWith('file://') || lower.startsWith('mailto:') || lower.startsWith('#')) return null;
  return href;
}

function parseBracketLink(s, start) {
  if (s[start] !== '[') return null;
  let depth = 0;
  let close = -1;
  for (let i = start; i < s.length; i++) {
    if (s[i] === '[') depth++;
    else if (s[i] === ']') {
      depth--;
      if (depth === 0) {
        close = i;
        break;
      }
    }
  }
  if (close === -1 || s[close + 1] !== '(') return null;
  let depthP = 0;
  let end = -1;
  for (let i = close + 1; i < s.length; i++) {
    if (s[i] === '(') depthP++;
    else if (s[i] === ')') {
      depthP--;
      if (depthP === 0) {
        end = i;
        break;
      }
    }
  }
  if (end === -1) return null;
  const label = s.slice(start + 1, close);
  const url = s.slice(close + 2, end).trim();
  if (!url) return null;
  return { label, url, end: end + 1 };
}

function renderInline(text, imagesVisible) {
  const s = String(text == null ? '' : text);
  let out = '';
  let i = 0;
  while (i < s.length) {
    const ch = s[i];
    if (ch === '\\' && i + 1 < s.length && /[\\`*_[\]()#+\-.!>]/.test(s[i + 1])) {
      out += escapeHTML(s[i + 1]);
      i += 2;
      continue;
    }
    if (ch === '`') {
      const end = s.indexOf('`', i + 1);
      if (end > i) {
        out += '<code>' + escapeHTML(s.slice(i + 1, end)) + '</code>';
        i = end + 1;
        continue;
      }
    }
    if (ch === '!' && s[i + 1] === '[') {
      const parsed = parseBracketLink(s, i + 1);
      if (parsed) {
        if (!imagesVisible) {
          out += escapeHTML(parsed.label || 'image');
        } else {
          const src = safeImageSrc(parsed.url);
          if (src) out += `<img src="${escapeAttr(src)}" alt="${escapeAttr(parsed.label)}" loading="lazy">`;
          else out += escapeHTML(s.slice(i, parsed.end));
        }
        i = parsed.end;
        continue;
      }
    }
    if (ch === '[') {
      const parsed = parseBracketLink(s, i);
      if (parsed) {
        const href = safeHref(parsed.url);
        if (href) {
          const lower = href.toLowerCase();
          let attrs;
          if (lower.startsWith('file://')) {
            attrs = ' class="plain-link file-link" rel="noopener noreferrer"';
          } else if (lower.startsWith('http://') || lower.startsWith('https://')) {
            attrs = ' target="_blank" rel="noopener noreferrer"';
          } else {
            attrs = ' rel="noopener noreferrer"';
          }
          out += `<a href="${escapeAttr(href)}"${attrs}>${renderInline(parsed.label, imagesVisible)}</a>`;
        } else {
          out += escapeHTML(s.slice(i, parsed.end));
        }
        i = parsed.end;
        continue;
      }
    }
    if ((ch === '*' || ch === '_') && s[i + 1] === ch) {
      const end = s.indexOf(ch + ch, i + 2);
      if (end > i + 2) {
        out += '<strong>' + renderInline(s.slice(i + 2, end), imagesVisible) + '</strong>';
        i = end + 2;
        continue;
      }
    }
    if (ch === '*' || ch === '_') {
      if (ch === '_' && i > 0 && /[A-Za-z0-9]/.test(s[i - 1])) {
        out += escapeHTML(ch);
        i += 1;
        continue;
      }
      const end = s.indexOf(ch, i + 1);
      if (end > i + 1 && !/\s/.test(s[i + 1])) {
        out += '<em>' + renderInline(s.slice(i + 1, end), imagesVisible) + '</em>';
        i = end + 1;
        continue;
      }
    }
    out += escapeHTML(ch);
    i += 1;
  }
  return out;
}

function isBlockStart(line) {
  return /^```/.test(line) ||
    /^#{1,6}\s+/.test(line) ||
    /^\s*[-+*]\s+/.test(line) ||
    /^\s*\d+[.)]\s+/.test(line) ||
    /^\s*>\s?/.test(line) ||
    /^\s*(?:-{3,}|\*{3,}|_{3,})\s*$/.test(line);
}

function renderMarkdown(src, opts) {
  const imagesVisible = !opts || opts.imagesVisible !== false;
  const text = String(src == null ? '' : src).replace(/\r\n?/g, '\n');
  if (!text.trim()) return '';
  const lines = text.split('\n');
  let html = '';
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (/^\s*$/.test(line)) {
      i++;
      continue;
    }
    const fence = line.match(/^```(.*)$/);
    if (fence) {
      const lang = fence[1].trim().replace(/[^A-Za-z0-9_-]/g, '');
      const code = [];
      i++;
      while (i < lines.length && !/^```\s*$/.test(lines[i])) {
        code.push(lines[i]);
        i++;
      }
      if (i < lines.length) i++;
      const cls = lang ? ` class="language-${escapeAttr(lang)}"` : '';
      html += `<pre><code${cls}>${escapeHTML(code.join('\n'))}</code></pre>`;
      continue;
    }
    const heading = line.match(/^(#{1,6})\s+(.*)$/);
    if (heading) {
      const level = heading[1].length;
      html += `<h${level}>${renderInline(heading[2], imagesVisible)}</h${level}>`;
      i++;
      continue;
    }
    if (/^\s*(?:-{3,}|\*{3,}|_{3,})\s*$/.test(line)) {
      html += '<hr>';
      i++;
      continue;
    }
    if (/^\s*[-+*]\s+/.test(line)) {
      const items = [];
      while (i < lines.length && /^\s*[-+*]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*[-+*]\s+/, ''));
        i++;
      }
      html += '<ul>' + items.map((it) => `<li>${renderInline(it, imagesVisible)}</li>`).join('') + '</ul>';
      continue;
    }
    if (/^\s*\d+[.)]\s+/.test(line)) {
      const items = [];
      while (i < lines.length && /^\s*\d+[.)]\s+/.test(lines[i])) {
        items.push(lines[i].replace(/^\s*\d+[.)]\s+/, ''));
        i++;
      }
      html += '<ol>' + items.map((it) => `<li>${renderInline(it, imagesVisible)}</li>`).join('') + '</ol>';
      continue;
    }
    if (/^\s*>\s?/.test(line)) {
      const quote = [];
      while (i < lines.length && /^\s*>\s?/.test(lines[i])) {
        quote.push(lines[i].replace(/^\s*>\s?/, ''));
        i++;
      }
      html += `<blockquote>${renderMarkdown(quote.join('\n'), { imagesVisible })}</blockquote>`;
      continue;
    }
    const para = [];
    while (i < lines.length && !/^\s*$/.test(lines[i]) && !isBlockStart(lines[i])) {
      para.push(lines[i]);
      i++;
    }
    if (para.length) {
      html += `<p>${para.map((l) => renderInline(l, imagesVisible)).join('<br>')}</p>`;
    } else {
      html += `<p>${renderInline(lines[i], imagesVisible)}</p>`;
      i++;
    }
  }
  return html;
}

/* ---- Theme / i18n static chrome ---- */

function applyTheme() {
  const theme = state.settings && (state.settings.theme === 'light' || state.settings.theme === 'dark') ? state.settings.theme : 'system';
  document.documentElement.dataset.theme = theme;
}

function applyI18n() {
  const lang = state.settings && state.settings.language === 'zh' ? 'zh' : 'en';
  document.documentElement.lang = lang === 'zh' ? 'zh-CN' : 'en';
  for (const el of document.querySelectorAll('[data-i18n]')) {
    el.textContent = t(el.dataset.i18n);
  }
  for (const el of document.querySelectorAll('[data-i18n-placeholder]')) {
    el.setAttribute('placeholder', t(el.dataset.i18nPlaceholder));
  }
  for (const el of document.querySelectorAll('[data-i18n-title]')) {
    el.setAttribute('title', t(el.dataset.i18nTitle));
  }
}

/* ---- Task maps and waiting helper ---- */

function buildTaskRefMap(tasks) {
  const map = new Map();
  const list = Array.isArray(tasks) ? tasks : state.boardTasks;
  for (const task of list) {
    if (task && task.ref) map.set(String(task.ref).toLowerCase(), task);
  }
  if (state.panel.detail && state.panel.detail.task && state.panel.detail.task.ref) {
    const p = state.panel.detail.task;
    if (!map.has(String(p.ref).toLowerCase())) map.set(String(p.ref).toLowerCase(), p);
  }
  return map;
}

function isWaitingTask(task, refMap) {
  // waiting_on is the service-resolved list of unfinished blockers; an absent
  // field means no blockers are currently unresolved.
  return !!(task && Array.isArray(task.waiting_on) && task.waiting_on.length > 0);
}

/* ---- Sidebar ---- */

function renderSidebar() {
  const projectList = $('project-list');
  const archivedList = $('archived-list');
  const archivedWrap = $('archived-wrap');
  if (!projectList || !archivedList || !archivedWrap) return;
  const homeBtn = $('sidebar-home');
  if (homeBtn) homeBtn.classList.toggle('active', state.view === 'home');
  const active = state.projects.filter((p) => !p.archived);
  const archived = state.projects.filter((p) => p.archived);
  projectList.innerHTML = active.length
    ? active.map((p) => projectItemHTML(p, true)).join('')
    : `<li class="muted project-empty">${escapeHTML(t('noProjectsTitle'))}</li>`;
  archivedWrap.classList.toggle('hidden', archived.length === 0);
  archivedList.innerHTML = archived.map((p) => projectItemHTML(p, false)).join('');
}

function projectItemHTML(project, draggable) {
  const isActive = state.view !== 'home' && project.slug === state.activeProject;
  return `<li class="project-item${isActive ? ' active' : ''}${project.archived ? ' archived' : ''}" data-slug="${escapeAttr(project.slug)}"${draggable ? ' draggable="true"' : ''}>
    ${draggable ? '<span class="drag-handle" aria-hidden="true">⋮⋮</span>' : ''}
    <button type="button" class="project-select" data-slug="${escapeAttr(project.slug)}">
      <span class="project-name">${escapeHTML(project.name)}</span>
      <span class="project-slug">${escapeHTML(project.slug)}</span>
    </button>
    <button type="button" class="project-menu-btn" data-slug="${escapeAttr(project.slug)}" title="${escapeAttr(t('projectMenu'))}">⋯</button>
  </li>`;
}

function renderTopbar() {
  const isHome = state.view === 'home';
  const label = $('active-project-label');
  if (label) {
    if (isHome) {
      label.textContent = t('home');
      label.title = '';
    } else {
      const project = activeProjectObj();
      if (project) {
        label.innerHTML = `${escapeHTML(project.name)}${project.archived ? ` <span class="badge badge-human">${escapeHTML(t('archived'))}</span>` : ''}`;
        label.title = project.slug;
      } else {
        label.textContent = t('selectProject');
        label.title = '';
      }
    }
  }
  const boardBtn = $('view-board-btn');
  const listBtn = $('view-list-btn');
  const overviewBtn = $('view-overview-btn');
  if (boardBtn) boardBtn.classList.toggle('active', state.view === 'board');
  if (listBtn) listBtn.classList.toggle('active', state.view === 'list');
  if (overviewBtn) overviewBtn.classList.toggle('active', state.view === 'overview');
  const viewToggle = document.querySelector('.view-toggle');
  if (viewToggle) viewToggle.classList.toggle('hidden', isHome);
  const newTaskBtn = $('new-task-btn');
  if (newTaskBtn) newTaskBtn.classList.toggle('hidden', isHome);
  const archivedLabel = document.querySelector('.archived-only-toggle');
  if (archivedLabel) archivedLabel.classList.toggle('hidden', isHome || state.view === 'overview');
  const humanToggle = $('human-only-toggle');
  if (humanToggle) humanToggle.checked = state.humanOnly;
  const archivedToggle = $('archived-only-toggle');
  if (archivedToggle) archivedToggle.checked = state.archivedOnly;
  const filterInput = $('filter-input');
  if (filterInput && filterInput.value !== state.filterQuery) filterInput.value = state.filterQuery;
}

function updateSidebarActive(activeId) {
  for (const id of ['sidebar-home', 'sidebar-settings', 'sidebar-whats-new', 'sidebar-about']) {
    const el = $(id);
    if (el) el.classList.toggle('active', id === activeId);
  }
}

function openNewProjectForm() {
  const form = $('new-project-form');
  const input = $('new-project-name');
  if (!form || !input) return;
  form.classList.remove('hidden');
  input.value = '';
  input.focus();
}

async function loadProjects() {
  try {
    const data = await api('/api/projects');
    state.projects = Array.isArray(data.projects) ? data.projects : [];
    const changed = ensureActiveProject();
    renderSidebar();
    renderTopbar();
    if (changed && state.view !== 'home') {
      if (state.view === 'overview') await loadOverview();
      else await loadBoard();
    }
  } catch (err) {
    showToast(err.message, 'error');
  }
}

async function selectProject(slug) {
  hideProjectMenu();
  if (state.activeProject !== slug) {
    state.activeProject = slug;
    saveActiveProject();
    state.selectedIds.clear();
    state.selectionAnchor = null;
    state.quickAdd = null;
    if (state.panel.open) closePanel();
    if (state.view === 'settings' || state.view === 'home') setView('board');
    renderSidebar();
    renderTopbar();
    renderBulkBar();
    if (state.view === 'overview') await loadOverview();
    else await loadBoard();
  } else if (state.view === 'settings' || state.view === 'home') {
    setView('board');
    await loadBoard();
  }
  closeSidebar();
}

function setSidebarOpen(open) {
  const app = $('app');
  const backdrop = $('sidebar-backdrop');
  const toggle = $('sidebar-toggle');
  if (app) app.classList.toggle('sidebar-open', open);
  if (backdrop) backdrop.classList.toggle('hidden', !open);
  if (toggle) toggle.setAttribute('aria-expanded', open ? 'true' : 'false');
}

function closeSidebar() {
  setSidebarOpen(false);
}

function hideProjectMenu() {
  const menu = $('project-menu');
  if (menu) menu.classList.add('hidden');
  state.projectMenuOpen = false;
}

function openProjectMenu(slug, anchor) {
  const menu = $('project-menu');
  const project = state.projects.find((p) => p.slug === slug);
  if (!menu || !project || !anchor) return;
  const action = project.archived ? 'restore' : 'archive';
  const label = project.archived ? t('restore') : t('archive');
  menu.innerHTML = `<button type="button" role="menuitem" data-project-action="${action}" data-slug="${escapeAttr(slug)}">${escapeHTML(label)}</button>`;
  menu.classList.remove('hidden');
  state.projectMenuOpen = true;
  const rect = anchor.getBoundingClientRect();
  const menuRect = menu.getBoundingClientRect();
  let left = rect.left;
  let top = rect.bottom + 2;
  if (left + menuRect.width > window.innerWidth - 6) left = window.innerWidth - menuRect.width - 6;
  if (top + menuRect.height > window.innerHeight - 6) top = rect.top - menuRect.height - 2;
  menu.style.left = Math.max(6, left) + 'px';
  menu.style.top = Math.max(6, top) + 'px';
}

async function archiveOrRestoreProject(slug, action) {
  try {
    await api(`/api/projects/${encodeURIComponent(slug)}/${action}`, { method: 'POST' });
    showToast(t(action === 'archive' ? 'projectArchived' : 'projectRestored'), 'ok');
    await loadProjects();
    if (state.view === 'home') await loadHome();
    else if (state.view === 'overview') await loadOverview();
    else if (state.activeProject === slug) await loadBoard();
  } catch (err) {
    showToast(err.message, 'error');
  }
}

async function reorderProjects(draggedSlug, targetSlug, after) {
  const activeSlugs = state.projects.filter((p) => !p.archived).map((p) => p.slug);
  const archivedSlugs = state.projects.filter((p) => p.archived).map((p) => p.slug);
  if (!activeSlugs.includes(draggedSlug)) return;
  const reduced = activeSlugs.filter((s) => s !== draggedSlug);
  if (!reduced.includes(targetSlug) && targetSlug !== draggedSlug) return;
  let insertAt = reduced.indexOf(targetSlug);
  if (insertAt === -1) insertAt = reduced.length;
  else if (after) insertAt += 1;
  reduced.splice(insertAt, 0, draggedSlug);
  const slugs = reduced.concat(archivedSlugs);
  try {
    await api('/api/projects/reorder', { method: 'PUT', body: { slugs } });
    await loadProjects();
  } catch (err) {
    showToast(err.message, 'error');
    await loadProjects();
  }
}

function clearProjectDragClasses() {
  for (const item of document.querySelectorAll('#project-list .project-item')) {
    item.classList.remove('drop-before', 'drop-after', 'dragging');
  }
}

/* ---- Bulk selection ---- */

function visibleBoardTasks() {
  return state.boardTasks.filter((task) => !state.humanOnly || task.human);
}

function updateSelectionClasses() {
  for (const card of document.querySelectorAll('#board .task-card')) {
    const id = Number(card.dataset.taskId);
    card.classList.toggle('selected', state.selectedIds.has(id));
  }
}

function renderBulkBar() {
  const bar = $('bulk-bar');
  if (!bar) return;
  const ids = Array.from(state.selectedIds);
  if (!ids.length) {
    bar.classList.add('hidden');
    bar.innerHTML = '';
    return;
  }
  bar.classList.remove('hidden');
  const columns = enabledColumns();
  const options = columns.map((c) => `<option value="${escapeAttr(c.status)}">${escapeHTML(t(c.key))}</option>`).join('');
  const tagsVisible = !isHidden('tags');
  bar.innerHTML = `<span class="bulk-count">${escapeHTML(t('selectedCount', { n: ids.length }))}</span>
    <label>${escapeHTML(t('moveTo'))} <select id="bulk-move-status">${options}</select></label>
    <button type="button" class="btn btn-small" id="bulk-move-btn">${escapeHTML(t('move'))}</button>
    ${tagsVisible ? `<input type="text" id="bulk-tag-input" placeholder="${escapeAttr(t('addTagBulk'))}" autocomplete="off"><button type="button" class="btn btn-small" id="bulk-tag-btn">${escapeHTML(t('addTagBulk'))}</button>` : ''}
    <button type="button" class="btn btn-small btn-danger" id="bulk-delete-btn">${escapeHTML(t('deleteSelected'))}</button>
    <button type="button" class="btn btn-small" id="bulk-clear-btn">${escapeHTML(t('clearSelection'))}</button>`;
}

function setSelection(ids) {
  state.selectedIds = new Set(ids);
  updateSelectionClasses();
  renderBulkBar();
}

function toggleSelection(taskId, additive) {
  if (additive) {
    if (state.selectedIds.has(taskId)) state.selectedIds.delete(taskId);
    else state.selectedIds.add(taskId);
    state.selectionAnchor = taskId;
  } else {
    state.selectedIds = new Set([taskId]);
    state.selectionAnchor = taskId;
  }
  updateSelectionClasses();
  renderBulkBar();
}

function rangeSelect(taskId) {
  const cards = Array.from(document.querySelectorAll('#board .task-card'));
  const ids = cards.map((c) => Number(c.dataset.taskId));
  let anchorId = state.selectionAnchor;
  if (anchorId == null || !ids.includes(anchorId)) {
    anchorId = state.selectedIds.size ? Array.from(state.selectedIds)[state.selectedIds.size - 1] : taskId;
  }
  const a = ids.indexOf(anchorId);
  const b = ids.indexOf(taskId);
  if (a < 0 || b < 0) {
    toggleSelection(taskId, true);
    return;
  }
  const lo = Math.min(a, b);
  const hi = Math.max(a, b);
  const next = new Set(state.selectedIds);
  for (let i = lo; i <= hi; i++) next.add(ids[i]);
  setSelection(next);
}

/* ---- Board rendering ---- */

function taskCardHTML(task, refMap) {
  const selected = state.selectedIds.has(task.id);
  const waits = effectiveWaits(task);
  const waiting = isWaitingTask(task, refMap);
  const badges = [];
  if (state.settings.priority_enabled && task.priority) {
    badges.push(`<span class="badge badge-priority">${escapeHTML(task.priority)}</span>`);
  }
  const dueBadge = dueBadgeHTML(task);
  if (dueBadge) badges.push(dueBadge);
  if (task.archived_at) badges.push(`<span class="badge badge-archived">${escapeHTML(t('archived'))}</span>`);
  if (task.blocked) badges.push(`<span class="badge badge-blocked">${escapeHTML(t('blocked'))}</span>`);
  if (task.human) badges.push(`<span class="badge badge-human">${escapeHTML(t('human'))}</span>`);
  if (task.escalated) badges.push(`<span class="badge badge-escalated">${escapeHTML(t('escalated'))}</span>`);
  if (!isHidden('comments') && task.comments) {
    badges.push(`<span class="badge" title="${escapeAttr(t('comments'))}">${escapeHTML(t('commentsShort'))} ${task.comments}</span>`);
  }
  if (!isHidden('images') && task.images) {
    badges.push(`<span class="badge" title="${escapeAttr(t('images'))}">${escapeHTML(t('imagesShort'))} ${task.images}</span>`);
  }
  if (!isHidden('tags') && Array.isArray(task.tags)) {
    for (const tag of task.tags) badges.push(`<span class="tag-chip">${escapeHTML(tag)}</span>`);
  }
  const doingMeta = task.status === 'doing'
    ? `<div class="task-doing-meta">${task.taken_by ? `<span>${escapeHTML(t('takenBy'))} ${escapeHTML(task.taken_by)}</span>` : ''}${relTimeHTML(task.updated_at)}</div>`
    : '';
  return `<article class="task-card${selected ? ' selected' : ''}${waiting ? ' waiting' : ''}${task.human ? ' is-human' : ''}" draggable="true" data-task-id="${task.id}" data-task-ref="${escapeAttr(task.ref)}" data-status="${escapeAttr(task.status)}">
    <div class="task-card-title">${escapeHTML(task.title)}</div>
    <div class="task-card-meta"><span class="task-ref">${escapeHTML(task.ref)}</span>${badges.join('')}</div>
    ${waiting ? `<div class="task-waiting">${escapeHTML(t('waitingOn'))}: ${waits.map((ref) => escapeHTML(ref)).join(', ')}</div>` : ''}
    ${doingMeta}
  </article>`;
}

function renderColumnHTML(col, tasks, refMap) {
  const canAdd = QUICK_ADD_STATUSES.has(col.status);
  const quick = canAdd && state.quickAdd && state.quickAdd.status === col.status;
  const quickHTML = quick ? `<form class="quick-add" data-status="${escapeAttr(col.status)}" autocomplete="off">
      <input class="quick-add-input" type="text" placeholder="${escapeAttr(t('taskTitlePlaceholder'))}" value="${escapeAttr(state.quickAdd.title || '')}" autocomplete="off">
      <div class="quick-add-actions">
        <button type="submit" class="btn btn-small btn-primary">${escapeHTML(t('add'))}</button>
        <button type="button" class="btn btn-small quick-add-cancel">${escapeHTML(t('cancel'))}</button>
      </div>
    </form>` : '';
  const addBtn = canAdd
    ? `<button type="button" class="column-add" data-status="${escapeAttr(col.status)}" title="${escapeAttr(t('newTaskIn', { column: t(col.key) }))}">+</button>`
    : '';
  return `<section class="column" data-status="${escapeAttr(col.status)}">
    <header class="column-header">
      <div class="column-title-wrap">
        <span class="column-title">${escapeHTML(t(col.key))}</span>
        <span class="column-count">${tasks.length}</span>
      </div>
      ${addBtn}
    </header>
    <div class="column-cards" data-status="${escapeAttr(col.status)}">
      ${quickHTML}
      ${tasks.map((task) => taskCardHTML(task, refMap)).join('')}
    </div>
  </section>`;
}

function renderBoard() {
  const board = $('board');
  if (!board) return;
  const hadQuickFocus = document.activeElement && document.activeElement.classList && document.activeElement.classList.contains('quick-add-input');
  const project = activeProjectObj();
  if (!project) {
    if (state.projects.length === 0) {
      board.innerHTML = `<div class="board-empty">
        <h2>${escapeHTML(t('noProjectsTitle'))}</h2>
        <p>${escapeHTML(t('noProjectsBody'))}</p>
        <button type="button" class="btn btn-primary" id="empty-new-project-btn">${escapeHTML(t('newProject'))}</button>
      </div>`;
    } else {
      board.innerHTML = `<div class="board-empty"><h2>${escapeHTML(t('selectProject'))}</h2></div>`;
    }
    renderBulkBar();
    return;
  }
  const visible = visibleBoardTasks();
  const visibleIds = new Set(visible.map((task) => task.id));
  let selectionChanged = false;
  for (const id of Array.from(state.selectedIds)) {
    if (!visibleIds.has(id)) {
      state.selectedIds.delete(id);
      selectionChanged = true;
    }
  }
  if (selectionChanged) renderBulkBar();
  const refMap = buildTaskRefMap();
  let html = '';
  for (const col of enabledColumns()) {
    const tasks = visible.filter((task) => task.status === col.status);
    html += renderColumnHTML(col, tasks, refMap);
  }
  board.innerHTML = html;
  updateSelectionClasses();
  renderBulkBar();
  if (state.quickAdd) {
    const input = board.querySelector('.quick-add-input');
    if (input && (hadQuickFocus || state.focusQuickAdd)) {
      input.focus();
      state.focusQuickAdd = false;
      try {
        input.setSelectionRange(input.value.length, input.value.length);
      } catch (_) {
        // ignore selection failure
      }
    }
  }
}

function openQuickAdd(status) {
  const project = activeProjectObj();
  if (!project) {
    showToast(t('errorNoProject'), 'error');
    return;
  }
  if (project.archived) {
    showToast(t('errorArchivedProject'), 'error');
    return;
  }
  if (state.view !== 'board') setView('board');
  const target = QUICK_ADD_STATUSES.has(status) ? status : 'todo';
  state.quickAdd = { status: target, title: '' };
  state.focusQuickAdd = true;
  renderBoard();
  const input = document.querySelector('#board .quick-add-input');
  if (input) {
    input.focus();
    input.select();
  }
}

/* ---- Task move / reorder ---- */

async function applyTaskMove(ids, targetStatus, beforeId) {
  const idSet = new Set(ids);
  let base = state.boardTasks;
  if (state.filterQuery.trim() && state.activeProject) {
    try {
      const data = await api('/api/board?done=all&project=' + encodeURIComponent(state.activeProject));
      if (Array.isArray(data.tasks)) base = data.tasks;
    } catch (_) {
      base = state.boardTasks;
    }
  }
  const dragged = base.filter((task) => idSet.has(task.id));
  if (!dragged.length) return;
  const statuses = enabledColumns().map((c) => c.status);
  if (!statuses.includes(targetStatus)) return;
  const original = {};
  const desired = {};
  for (const st of statuses) {
    original[st] = base.filter((task) => task.status === st);
    desired[st] = original[st].filter((task) => !idSet.has(task.id));
  }
  let insertAt = desired[targetStatus].length;
  if (beforeId != null) {
    const idx = desired[targetStatus].findIndex((task) => task.id === beforeId);
    if (idx >= 0) insertAt = idx;
  }
  desired[targetStatus].splice(insertAt, 0, ...dragged);

  const patches = [];
  for (const st of statuses) {
    const oldIds = original[st].map((task) => task.id).join(',');
    const newIds = desired[st].map((task) => task.id).join(',');
    if (oldIds === newIds) continue;
    desired[st].forEach((task, idx) => {
      const patch = { position: idx };
      if (task.status !== st) patch.status = st;
      patches.push({ ref: task.ref, patch });
    });
  }
  if (!patches.length) return;
  try {
    for (const item of patches) {
      await api('/api/tasks/' + encodeURIComponent(item.ref), { method: 'PATCH', body: Object.assign({ force: true }, item.patch) });
    }
  } catch (err) {
    showToast(err.message, 'error');
  }
  await loadBoard();
}

async function bulkMoveSelected(targetStatus) {
  const ids = Array.from(state.selectedIds);
  if (!ids.length) return;
  await applyTaskMove(ids, targetStatus, null);
  state.selectedIds.clear();
  updateSelectionClasses();
  renderBulkBar();
}

async function bulkTagSelected(rawTag) {
  const tag = String(rawTag || '').trim();
  if (!tag) return;
  if (isHidden('tags')) return;
  const ids = Array.from(state.selectedIds);
  const tasks = state.boardTasks.filter((task) => ids.includes(task.id));
  if (!tasks.length) return;
  try {
    for (const task of tasks) {
      const existing = Array.isArray(task.tags) ? task.tags.slice() : [];
      if (existing.includes(tag)) continue;
      existing.push(tag);
      await api('/api/tasks/' + encodeURIComponent(task.ref), { method: 'PATCH', body: { tags: existing, force: true } });
    }
    showToast(t('saved'), 'ok');
  } catch (err) {
    showToast(err.message, 'error');
  }
  await loadBoard();
}

async function bulkDeleteSelected() {
  const ids = Array.from(state.selectedIds);
  if (!ids.length) return;
  if (!window.confirm(t('confirmDeleteSelected', { n: ids.length }))) return;
  const tasks = state.boardTasks.filter((task) => ids.includes(task.id));
  try {
    for (const task of tasks) {
      await api('/api/tasks/' + encodeURIComponent(task.ref), { method: 'DELETE' });
    }
    if (state.panel.open && ids.includes(state.panel.taskId)) closePanel();
    state.selectedIds.clear();
    renderBulkBar();
    await loadBoard();
  } catch (err) {
    showToast(err.message, 'error');
    await loadBoard();
  }
}

/* ---- Drag and drop, rubber-band selection ---- */

function clearDropMarker() {
  for (const marker of document.querySelectorAll('.drop-marker')) marker.remove();
  for (const col of document.querySelectorAll('#board .column')) col.classList.remove('drag-over');
}

function clearDragState() {
  state.draggedIds = [];
  state.dropTarget = null;
  clearDropMarker();
  for (const card of document.querySelectorAll('#board .task-card.dragging')) card.classList.remove('dragging');
}

function onBoardDragStart(e) {
  const card = e.target.closest('.task-card');
  if (!card) return;
  const id = Number(card.dataset.taskId);
  if (!state.selectedIds.has(id)) {
    state.selectedIds = new Set([id]);
    state.selectionAnchor = id;
    updateSelectionClasses();
    renderBulkBar();
  }
  state.draggedIds = state.boardTasks.filter((task) => state.selectedIds.has(task.id)).map((task) => task.id);
  if (!state.draggedIds.length) state.draggedIds = [id];
  for (const c of document.querySelectorAll('#board .task-card')) {
    if (state.draggedIds.includes(Number(c.dataset.taskId))) c.classList.add('dragging');
  }
  if (e.dataTransfer) {
    e.dataTransfer.effectAllowed = 'move';
    try {
      e.dataTransfer.setData('text/plain', card.dataset.taskRef || String(id));
    } catch (_) {
      // ignore dataTransfer errors in unusual browsers
    }
  }
}

function onBoardDragEnd() {
  clearDragState();
}

function computeDropTarget(clientY, column) {
  const cardsEl = column.querySelector('.column-cards');
  if (!cardsEl) return { status: column.dataset.status, beforeId: null };
  const cards = Array.from(cardsEl.querySelectorAll('.task-card')).filter((c) => !c.classList.contains('dragging'));
  let beforeId = null;
  for (const c of cards) {
    const rect = c.getBoundingClientRect();
    if (clientY < rect.top + rect.height / 2) {
      beforeId = Number(c.dataset.taskId);
      break;
    }
  }
  return { status: column.dataset.status, beforeId };
}

function onBoardDragOver(e) {
  if (!state.draggedIds.length) return;
  const column = e.target.closest('.column');
  if (!column) return;
  const cardsEl = column.querySelector('.column-cards');
  if (!cardsEl) return;
  e.preventDefault();
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
  const target = computeDropTarget(e.clientY, column);
  state.dropTarget = target;
  let marker = cardsEl.querySelector('.drop-marker');
  if (!marker) {
    marker = document.createElement('div');
    marker.className = 'drop-marker';
  }
  marker.remove();
  if (target.beforeId != null) {
    const beforeEl = cardsEl.querySelector(`.task-card[data-task-id="${target.beforeId}"]`);
    if (beforeEl) cardsEl.insertBefore(marker, beforeEl);
    else cardsEl.appendChild(marker);
  } else {
    cardsEl.appendChild(marker);
  }
  for (const col of document.querySelectorAll('#board .column')) {
    col.classList.toggle('drag-over', col === column);
  }
}

async function onBoardDrop(e) {
  if (!state.draggedIds.length) return;
  const column = e.target.closest('.column');
  if (!column) return;
  e.preventDefault();
  const target = state.dropTarget && state.dropTarget.status === column.dataset.status
    ? state.dropTarget
    : computeDropTarget(e.clientY, column);
  const ids = state.draggedIds.slice();
  const status = target.status;
  const beforeId = target.beforeId;
  clearDragState();
  await applyTaskMove(ids, status, beforeId);
  state.selectedIds.clear();
  updateSelectionClasses();
  renderBulkBar();
}

let selectionBand = null;

function onBoardMouseDown(e) {
  if (e.button !== 0) return;
  if (e.target.closest('.task-card, button, input, select, textarea, a, form, .column-header')) return;
  selectionBand = {
    startX: e.clientX,
    startY: e.clientY,
    additive: !!(e.metaKey || e.ctrlKey || e.shiftKey),
    base: new Set(state.selectedIds),
    moved: false,
    el: null,
  };
  document.addEventListener('mousemove', onBandMouseMove);
  document.addEventListener('mouseup', onBandMouseUp);
}

function onBandMouseMove(e) {
  if (!selectionBand) return;
  const dx = Math.abs(e.clientX - selectionBand.startX);
  const dy = Math.abs(e.clientY - selectionBand.startY);
  if (!selectionBand.moved && dx < 5 && dy < 5) return;
  if (!selectionBand.moved) {
    selectionBand.moved = true;
    document.body.classList.add('band-selecting');
    selectionBand.el = document.createElement('div');
    selectionBand.el.className = 'selection-band';
    document.body.appendChild(selectionBand.el);
  }
  const left = Math.min(e.clientX, selectionBand.startX);
  const top = Math.min(e.clientY, selectionBand.startY);
  const width = Math.abs(e.clientX - selectionBand.startX);
  const height = Math.abs(e.clientY - selectionBand.startY);
  selectionBand.el.style.left = left + 'px';
  selectionBand.el.style.top = top + 'px';
  selectionBand.el.style.width = width + 'px';
  selectionBand.el.style.height = height + 'px';
  const rect = { left, top, right: left + width, bottom: top + height };
  const hits = new Set(selectionBand.additive ? selectionBand.base : []);
  for (const card of document.querySelectorAll('#board .task-card')) {
    const r = card.getBoundingClientRect();
    const intersects = !(r.right < rect.left || r.left > rect.right || r.bottom < rect.top || r.top > rect.bottom);
    if (intersects) hits.add(Number(card.dataset.taskId));
  }
  state.selectedIds = hits;
  for (const card of document.querySelectorAll('#board .task-card')) {
    card.classList.toggle('selected', state.selectedIds.has(Number(card.dataset.taskId)));
  }
  renderBulkBar();
}

function onBandMouseUp() {
  if (!selectionBand) return;
  if (selectionBand.el) selectionBand.el.remove();
  document.body.classList.remove('band-selecting');
  document.removeEventListener('mousemove', onBandMouseMove);
  document.removeEventListener('mouseup', onBandMouseUp);
  const wasMoved = selectionBand.moved;
  selectionBand = null;
  if (wasMoved) {
    updateSelectionClasses();
    renderBulkBar();
  }
}

/* ---- List view ---- */

function sortKeyValue(task, key) {
  switch (key) {
    case 'title': return String(task.title || '').toLowerCase();
    case 'ref': return [String(task.project || '').toLowerCase(), Number(task.number || 0)];
    case 'project': return String(task.project || '').toLowerCase();
    case 'status': return statusOrder(task.status);
    case 'priority': return priorityRank(task.priority);
    case 'due': return task.due_date || '9999-12-31';
    case 'tags': return Array.isArray(task.tags) ? task.tags.join(',').toLowerCase() : '';
    case 'human': return task.human ? 1 : 0;
    case 'duration': return task.doing_to_done_seconds == null ? -1 : (Number(task.doing_to_done_seconds) || 0);
    case 'updated': return Date.parse(task.updated_at || '') || 0;
    default: return '';
  }
}

function compareSortValues(a, b) {
  if (Array.isArray(a) && Array.isArray(b)) {
    for (let i = 0; i < Math.max(a.length, b.length); i++) {
      const av = a[i];
      const bv = b[i];
      if (typeof av === 'number' && typeof bv === 'number') {
        if (av !== bv) return av - bv;
      } else if (String(av) !== String(bv)) {
        return String(av).localeCompare(String(bv));
      }
    }
    return 0;
  }
  if (typeof a === 'number' && typeof b === 'number') return a - b;
  return String(a).localeCompare(String(b));
}

function sortTasks(tasks, sort) {
  const list = tasks.slice();
  const key = sort && sort.key ? sort.key : 'status';
  const dir = sort && sort.dir < 0 ? -1 : 1;
  list.sort((a, b) => {
    const cmp = compareSortValues(sortKeyValue(a, key), sortKeyValue(b, key));
    if (cmp !== 0) return cmp * dir;
    return (a.id || 0) - (b.id || 0);
  });
  return list;
}

function groupTasks(tasks, group) {
  if (group === 'status') {
    const out = [];
    for (const col of enabledColumns()) {
      const items = tasks.filter((task) => task.status === col.status);
      if (items.length) out.push({ label: t(col.key), tasks: items });
    }
    return out;
  }
  if (group === 'priority' && state.settings.priority_enabled) {
    const map = new Map();
    for (const task of tasks) {
      const p = String(task.priority || 'P2').toUpperCase();
      if (!map.has(p)) map.set(p, []);
      map.get(p).push(task);
    }
    return ['P0', 'P1', 'P2', 'P3'].filter((p) => map.has(p)).map((p) => ({ label: p, tasks: map.get(p) }));
  }
  return [{ label: '', tasks }];
}

function listRowHTML(task, cols, colStyle, refMap) {
  const waiting = isWaitingTask(task, refMap);
  const cells = cols.map((c) => {
    switch (c.key) {
      case 'title': {
        const badges = [];
        const dueBadge = dueBadgeHTML(task);
        if (dueBadge) badges.push(dueBadge);
        if (task.archived_at) badges.push(`<span class="badge badge-archived">${escapeHTML(t('archived'))}</span>`);
        if (task.blocked) badges.push(`<span class="badge badge-blocked">${escapeHTML(t('blocked'))}</span>`);
        if (task.taken_by) badges.push(`<span class="badge">${escapeHTML(t('takenBy'))} ${escapeHTML(task.taken_by)}</span>`);
        if (task.escalated) badges.push(`<span class="badge badge-escalated">${escapeHTML(t('escalated'))}</span>`);
        if (waiting) badges.push(`<span class="badge">${escapeHTML(t('waitingOn'))}</span>`);
        return `<div class="col-title list-title-cell"><span class="list-title-text" title="${escapeAttr(task.title)}">${escapeHTML(task.title)}</span>${badges.join('')}</div>`;
      }
      case 'ref':
        return `<div class="col-ref"><span class="task-ref">${escapeHTML(task.ref)}</span></div>`;
      case 'project':
        return `<div class="col-project">${escapeHTML(task.project)}</div>`;
      case 'status':
        return `<div class="col-status"><span class="badge">${escapeHTML(statusLabel(task.status))}</span></div>`;
      case 'priority':
        return `<div class="col-priority">${task.priority ? `<span class="badge badge-priority">${escapeHTML(task.priority)}</span>` : '—'}</div>`;
      case 'due':
        return `<div class="col-due">${dueBadgeHTML(task) || '<span class="muted">—</span>'}</div>`;
      case 'tags':
        return `<div class="col-tags">${Array.isArray(task.tags) ? task.tags.map((tag) => `<span class="tag-chip">${escapeHTML(tag)}</span>`).join(' ') : ''}</div>`;
      case 'human':
        return `<div class="col-human">${task.human ? `<span class="badge badge-human">${escapeHTML(t('yes'))}</span>` : `<span class="muted">${escapeHTML(t('no'))}</span>`}</div>`;
      case 'duration': {
        if (task.doing_to_done_seconds == null) return `<div class="col-duration"><span class="muted">—</span></div>`;
        const tip = [
          task.doing_started_at ? `${t('columnDoing')}: ${absoluteTime(task.doing_started_at)}` : '',
          task.done_at ? `${t('columnDone')}: ${absoluteTime(task.done_at)}` : '',
        ].filter(Boolean).join(' → ');
        return `<div class="col-duration"${tip ? ` title="${escapeAttr(tip)}"` : ''}>${escapeHTML(formatDuration(task.doing_to_done_seconds))}</div>`;
      }
      case 'updated':
        return `<div class="col-updated">${relTimeHTML(task.updated_at)}</div>`;
      default:
        return '';
    }
  }).join('');
  return `<div class="list-row task-row${waiting ? ' waiting' : ''}" style="--list-cols:${colStyle}" data-task-id="${task.id}" data-task-ref="${escapeAttr(task.ref)}">${cells}</div>`;
}

function renderList() {
  const el = $('list-view');
  if (!el) return;
  const project = activeProjectObj();
  if (!project) {
    el.innerHTML = `<div class="list-empty">${escapeHTML(state.projects.length ? t('selectProject') : t('noProjectsTitle'))}</div>`;
    return;
  }
  if (state.listGroup === 'priority' && !state.settings.priority_enabled) state.listGroup = 'none';
  const visible = visibleBoardTasks();
  const refMap = buildTaskRefMap();
  const cols = [
    { key: 'title', label: t('sortTitle'), width: 'minmax(190px, 2.4fr)', min: 190 },
    { key: 'ref', label: t('sortRef'), width: '96px', min: 96 },
    { key: 'project', label: t('sortProject'), width: '110px', min: 110 },
    { key: 'status', label: t('sortStatus'), width: '92px', min: 92 },
  ];
  if (state.settings.priority_enabled) cols.push({ key: 'priority', label: t('sortPriority'), width: '78px', min: 78 });
  cols.push({ key: 'due', label: t('sortDue'), width: '104px', min: 104 });
  if (!isHidden('tags')) cols.push({ key: 'tags', label: t('sortTags'), width: 'minmax(100px, 1.2fr)', min: 100 });
  cols.push({ key: 'human', label: t('sortHuman'), width: '66px', min: 66 });
  cols.push({ key: 'duration', label: t('sortDuration'), width: '92px', min: 92 });
  cols.push({ key: 'updated', label: t('sortUpdated'), width: '96px', min: 96 });
  const colStyle = cols.map((c) => c.width).join(' ');
  const listMin = cols.reduce((sum, c) => sum + c.min, 0) + (cols.length - 1) * 8 + 20;
  const header = `<div class="list-row list-header" style="--list-cols:${colStyle}">${cols.map((c) => `<button type="button" class="list-sort col-${c.key}" data-sort-key="${c.key}">${escapeHTML(c.label)}${state.listSort.key === c.key ? (state.listSort.dir > 0 ? ' ▲' : ' ▼') : ''}</button>`).join('')}</div>`;
  const sorted = sortTasks(visible, state.listSort);
  const groups = groupTasks(sorted, state.listGroup);
  let tableHtml = '';
  if (!visible.length) {
    tableHtml = `<div class="list-empty">${escapeHTML(t('noTasksList'))}</div>`;
  } else {
    for (const group of groups) {
      if (!group.tasks.length) continue;
      if (group.label) {
        tableHtml += `<div class="list-group-head">${escapeHTML(group.label)} <span class="muted">(${group.tasks.length})</span></div>`;
      }
      for (const task of group.tasks) {
        tableHtml += listRowHTML(task, cols, colStyle, refMap);
      }
    }
  }
  const groupOptions = `<option value="none"${state.listGroup === 'none' ? ' selected' : ''}>${escapeHTML(t('groupNone'))}</option>
    <option value="status"${state.listGroup === 'status' ? ' selected' : ''}>${escapeHTML(t('groupStatus'))}</option>
    ${state.settings.priority_enabled ? `<option value="priority"${state.listGroup === 'priority' ? ' selected' : ''}>${escapeHTML(t('groupPriority'))}</option>` : ''}`;
  el.innerHTML = `<div class="list-toolbar">
      <label>${escapeHTML(t('listGroupBy'))} <select id="list-group">${groupOptions}</select></label>
      <span class="muted">${escapeHTML(t('listCount', { n: visible.length }))}</span>
    </div>
    <div class="list-table" style="--list-min:${listMin}px">${header}${tableHtml}</div>`;
}

/* ---- Task panel ---- */

function openTaskPanel(ref) {
  if (!ref) return;
  state.panel.loadToken++;
  const token = state.panel.loadToken;
  state.panel.open = true;
  state.panel.ref = ref;
  state.panel.taskId = null;
  state.panel.detail = null;
  state.panel.tags = [];
  state.panel.waits = [];
  state.panel.uploadedImages = [];
  state.panel.dirty = false;
  state.panel.waitSearch = '';
  state.panel.projectTasks = [];
  state.panel.expanded = false;
  const panelEl = $('task-panel');
  if (panelEl) {
    panelEl.classList.remove('hidden');
    panelEl.classList.remove('expanded');
  }
  hidePanelError();
  const refEl = $('panel-ref');
  if (refEl) refEl.textContent = ref;
  const badgeEl = $('panel-status-badge');
  if (badgeEl) badgeEl.textContent = '';
  const bodyEl = $('panel-body');
  if (bodyEl) bodyEl.innerHTML = `<p class="muted">${escapeHTML(t('panelLoading'))}</p>`;

  loadPanelDetail(ref, token).then((ok) => {
    if (!ok && token === state.panel.loadToken) {
      closePanel();
    }
  });
}

async function loadPanelDetail(ref, token) {
  try {
    const detail = await api('/api/tasks/' + encodeURIComponent(ref));
    if (token !== state.panel.loadToken) return false;
    state.panel.detail = detail;
    state.panel.ref = detail.task.ref;
    state.panel.taskId = detail.task.id;
    state.panel.tags = Array.isArray(detail.task.tags) ? detail.task.tags.slice() : [];
    state.panel.waits = Array.isArray(detail.waits_on)
      ? detail.waits_on.slice()
      : (Array.isArray(detail.task.waits_on) ? detail.task.waits_on.slice() : []);
    state.panel.waitSearch = '';
    state.panel.dirty = false;
    await loadPanelProjectTasks(detail.task.project, token);
    if (token !== state.panel.loadToken) return false;
    renderPanel();
    return true;
  } catch (err) {
    if (token !== state.panel.loadToken) return false;
    showToast(err.message, 'error');
    return false;
  }
}

async function loadPanelProjectTasks(projectSlug, token) {
  try {
    const data = await api('/api/board?done=all&project=' + encodeURIComponent(projectSlug));
    if (token === state.panel.loadToken) state.panel.projectTasks = Array.isArray(data.tasks) ? data.tasks : [];
  } catch (_) {
    if (token === state.panel.loadToken) state.panel.projectTasks = [];
  }
}

async function reloadPanelDetail(resetForm) {
  if (!state.panel.open || !state.panel.ref) return;
  const token = ++state.panel.loadToken;
  const ref = state.panel.ref;
  try {
    const detail = await api('/api/tasks/' + encodeURIComponent(ref));
    if (token !== state.panel.loadToken) return;
    state.panel.detail = detail;
    state.panel.ref = detail.task.ref;
    state.panel.taskId = detail.task.id;
    if (resetForm) {
      state.panel.tags = Array.isArray(detail.task.tags) ? detail.task.tags.slice() : [];
      state.panel.waits = Array.isArray(detail.waits_on) ? detail.waits_on.slice() : [];
      state.panel.waitSearch = '';
      state.panel.dirty = false;
    }
    await loadPanelProjectTasks(detail.task.project, token);
    if (token !== state.panel.loadToken) return;
    renderPanel();
  } catch (err) {
    if (token !== state.panel.loadToken) return;
    showToast(err.message, 'error');
  }
}

function closePanel() {
  state.panel.loadToken++;
  state.panel.open = false;
  state.panel.ref = null;
  state.panel.taskId = null;
  state.panel.detail = null;
  state.panel.tags = [];
  state.panel.waits = [];
  state.panel.uploadedImages = [];
  state.panel.dirty = false;
  state.panel.waitSearch = '';
  state.panel.projectTasks = [];
  state.panel.expanded = false;
  const panelEl = $('task-panel');
  if (panelEl) {
    panelEl.classList.add('hidden');
    panelEl.classList.remove('expanded');
  }
  const bodyEl = $('panel-body');
  if (bodyEl) bodyEl.innerHTML = '';
  hidePanelError();
}

function markPanelDirty() {
  if (!state.panel.open) return;
  state.panel.dirty = true;
}

function renderTagsEditor(focusAfter) {
  const el = $('tags-editor');
  if (!el) return;
  const chips = state.panel.tags.map((tag, idx) => `<span class="tag-chip">${escapeHTML(tag)}<button type="button" class="chip-remove" data-remove-tag="${idx}" aria-label="Remove tag">×</button></span>`).join('');
  el.innerHTML = `${chips}<input id="tag-input" type="text" placeholder="${escapeAttr(t('addTag'))}" autocomplete="off">`;
  if (focusAfter) {
    const input = $('tag-input');
    if (input) input.focus();
  }
}

function renderWaitsEditor() {
  const el = $('waits-editor');
  if (!el) return;
  const chips = state.panel.waits.map((ref, idx) => `<span class="tag-chip">${escapeHTML(ref)}<button type="button" class="chip-remove" data-remove-wait="${idx}" aria-label="Remove wait">×</button></span>`).join('');
  el.innerHTML = `${chips}<input id="waits-search" type="text" placeholder="${escapeAttr(t('waitsOnSearch'))}" value="${escapeAttr(state.panel.waitSearch)}" autocomplete="off"><div id="waits-results" class="picker-results"></div>`;
  renderWaitsResults();
}

function renderWaitsResults() {
  const el = $('waits-results');
  if (!el) return;
  const query = String(state.panel.waitSearch || '').trim().toLowerCase();
  if (!query) {
    el.innerHTML = '';
    return;
  }
  const task = state.panel.detail && state.panel.detail.task;
  const selfRef = task ? String(task.ref).toLowerCase() : '';
  const selected = new Set(state.panel.waits.map((r) => String(r).toLowerCase()));
  const list = state.panel.projectTasks.filter((candidate) => {
    const ref = String(candidate.ref || '').toLowerCase();
    if (ref === selfRef || selected.has(ref)) return false;
    return ref.includes(query) || String(candidate.title || '').toLowerCase().includes(query);
  }).slice(0, 20);
  if (!list.length) {
    el.innerHTML = `<div class="muted picker-empty">${escapeHTML(t('waitsOnSearchEmpty'))}</div>`;
    return;
  }
  el.innerHTML = list.map((candidate) => `<button type="button" class="picker-result" data-wait-ref="${escapeAttr(candidate.ref)}">
    <span class="picker-ref">${escapeHTML(candidate.ref)}</span>
    <span class="picker-title">${escapeHTML(candidate.title)}</span>
    <span class="badge">${escapeHTML(statusLabel(candidate.status))}</span>
  </button>`).join('');
}

function renderCommentsList(comments) {
  const el = $('comments-list');
  if (!el) return;
  el.innerHTML = commentsListHTML(comments);
}

function commentsListHTML(comments) {
  if (!Array.isArray(comments) || !comments.length) {
    return `<p class="muted">${escapeHTML(t('noComments'))}</p>`;
  }
  const imagesVisible = !isHidden('images');
  return comments.map((comment) => `<div class="comment${comment.author === 'human' ? ' comment-human' : ''}">
    <div class="comment-head">
      <span class="comment-author">${escapeHTML(comment.author || 'human')}</span>
      ${relTimeHTML(comment.created_at)}
    </div>
    <div class="comment-body markdown">${renderMarkdown(comment.body || '', { imagesVisible })}</div>
  </div>`).join('');
}

function extractImageEntries() {
  const seen = new Set();
  const entries = [];
  for (const img of state.panel.uploadedImages) {
    if (!img || !img.url || seen.has(img.url)) continue;
    seen.add(img.url);
    entries.push({ url: img.url, name: img.filename || img.url.split('/').pop() || 'image' });
  }
  const sources = [];
  if (state.panel.detail && state.panel.detail.task && state.panel.detail.task.description) {
    sources.push(state.panel.detail.task.description);
  }
  const descEl = $('panel-description');
  if (descEl) sources.push(descEl.value);
  if (state.panel.detail && Array.isArray(state.panel.detail.comments)) {
    for (const c of state.panel.detail.comments) if (c && c.body) sources.push(c.body);
  }
  const commentEl = $('comment-input');
  if (commentEl && commentEl.value) sources.push(commentEl.value);
  const re = /!\[([^\]]*)\]\(([^)]+)\)/g;
  for (const src of sources) {
    re.lastIndex = 0;
    let m;
    while ((m = re.exec(src))) {
      const url = safeImageSrc(m[2]);
      if (!url || seen.has(url)) continue;
      seen.add(url);
      entries.push({ url, name: m[1] || url.split('/').pop() || 'image' });
    }
  }
  return entries;
}

function renderImagePreviews() {
  const el = $('image-previews');
  if (!el || !state.panel.detail) return;
  if (isHidden('images')) {
    el.innerHTML = '';
    return;
  }
  const entries = extractImageEntries();
  if (!entries.length) {
    el.innerHTML = '';
    return;
  }
  el.innerHTML = entries.map((entry) => `<div class="image-preview">
    <a href="${escapeAttr(entry.url)}" target="_blank" rel="noopener noreferrer"><img src="${escapeAttr(entry.url)}" alt="${escapeAttr(entry.name)}" loading="lazy"></a>
    <a href="${escapeAttr(entry.url)}" target="_blank" rel="noopener noreferrer">${escapeHTML(entry.name)}</a>
  </div>`).join('');
}

function urlPreviewHTML(raw) {
  const url = String(raw || '').trim();
  if (!url) return '';
  const href = safeHref(url);
  if (!href) return `<span class="muted">${escapeHTML(url)}</span>`;
  const lower = href.toLowerCase();
  const target = lower.startsWith('http://') || lower.startsWith('https://') ? ' target="_blank" rel="noopener noreferrer"' : ' rel="noopener noreferrer"';
  return `<a href="${escapeAttr(href)}"${target}>${escapeHTML(url)}</a>`;
}

function tagsEditorHTML() {
  const chips = state.panel.tags.map((tag, idx) => `<span class="tag-chip">${escapeHTML(tag)}<button type="button" class="chip-remove" data-remove-tag="${idx}" aria-label="Remove tag">×</button></span>`).join('');
  return `<div class="tags-editor" id="tags-editor">${chips}<input id="tag-input" type="text" placeholder="${escapeAttr(t('addTag'))}" autocomplete="off"></div>`;
}

function waitsEditorHTML() {
  const chips = state.panel.waits.map((ref, idx) => `<span class="tag-chip">${escapeHTML(ref)}<button type="button" class="chip-remove" data-remove-wait="${idx}" aria-label="Remove wait">×</button></span>`).join('');
  return `<div class="waits-editor" id="waits-editor">${chips}<input id="waits-search" type="text" placeholder="${escapeAttr(t('waitsOnSearch'))}" value="${escapeAttr(state.panel.waitSearch)}" autocomplete="off"><div id="waits-results" class="picker-results"></div></div>`;
}

function renderPanel() {
  if (!state.panel.open || !state.panel.detail) return;
  const detail = state.panel.detail;
  const task = detail.task;
  const settings = state.settings;
  const comments = Array.isArray(detail.comments) ? detail.comments : [];
  const blocks = Array.isArray(detail.blocks) ? detail.blocks : [];
  const refEl = $('panel-ref');
  if (refEl) refEl.textContent = task.ref;
  const badgeEl = $('panel-status-badge');
  if (badgeEl) badgeEl.textContent = statusLabel(task.status);

  const enabled = enabledColumns();
  const statusCols = enabled.slice();
  if (!statusCols.some((c) => c.status === task.status)) {
    const current = COLUMNS.find((c) => c.status === task.status);
    if (current) statusCols.push(current);
  }
  const statusOptions = statusCols.map((c) => `<option value="${escapeAttr(c.status)}"${c.status === task.status ? ' selected' : ''}>${escapeHTML(t(c.key))}</option>`).join('');

  const priorityHTML = settings.priority_enabled ? `<div class="panel-field">
      <label for="panel-priority">${escapeHTML(t('priority'))}</label>
      <select id="panel-priority">
        <option value=""${!task.priority ? ' selected' : ''}>${escapeHTML(t('priorityUnset'))}</option>
        ${['P0', 'P1', 'P2', 'P3'].map((p) => `<option value="${p}"${task.priority === p ? ' selected' : ''}>${p}</option>`).join('')}
      </select>
    </div>` : '';

  const dueHTML = `<div class="panel-field">
      <label for="panel-due">${escapeHTML(t('dueDate'))}</label>
      <input id="panel-due" type="date" value="${escapeAttr(task.due_date || '')}">
    </div>`;

  const descriptionHTML = !isHidden('description') ? `<div class="panel-field">
      <label for="panel-description">${escapeHTML(t('description'))} <span class="hint">Markdown</span></label>
      <textarea id="panel-description" rows="6" placeholder="${escapeAttr(t('descriptionPlaceholder'))}">${escapeHTML(task.description || '')}</textarea>
      <div class="markdown-preview" id="description-preview">${renderMarkdown(task.description || '', { imagesVisible: !isHidden('images') })}</div>
    </div>` : '';

  const tagsHTML = !isHidden('tags') ? `<div class="panel-field">
      <label>${escapeHTML(t('tags'))}</label>
      ${tagsEditorHTML()}
    </div>` : '';

  const urlHTML = !isHidden('url') ? `<div class="panel-field">
      <label for="panel-url">${escapeHTML(t('url'))}</label>
      <input id="panel-url" type="text" value="${escapeAttr(task.url || '')}" placeholder="${escapeAttr(t('urlPlaceholder'))}" autocomplete="off">
      <div class="hint" id="panel-url-preview">${urlPreviewHTML(task.url || '')}</div>
    </div>` : '';

  const blocksHTML = blocks.length
    ? `<div class="blocks-list">${escapeHTML(t('waitsOnBlocks'))}: ${blocks.map((b) => escapeHTML(b)).join(', ')}</div>`
    : '';

  const waitsHTML = `<div class="panel-field">
      <label>${escapeHTML(t('waitsOn'))}</label>
      ${waitsEditorHTML()}
      ${blocksHTML}
    </div>`;

  const commentsHTML = !isHidden('comments') ? `<div class="panel-section" id="comments-section">
      <h3>${escapeHTML(t('comments'))} (<span id="comments-count">${comments.length}</span>)</h3>
      <div class="comments-list" id="comments-list">${commentsListHTML(comments)}</div>
      <div class="comment-add">
        <textarea id="comment-input" rows="3" placeholder="${escapeAttr(t('commentPlaceholder'))}"></textarea>
        <button type="button" id="comment-add-btn" class="btn btn-small">${escapeHTML(t('addComment'))}</button>
      </div>
    </div>` : '';

  const imagesHTML = !isHidden('images') ? `<div class="panel-section" id="images-section">
      <h3>${escapeHTML(t('images'))} (${Number(task.images || 0)})</h3>
      <div class="image-drop" id="image-drop">
        <p>${escapeHTML(t('imageHint'))} <button type="button" id="image-pick-btn" class="btn btn-small">${escapeHTML(t('chooseImage'))}</button></p>
        <input type="file" id="image-file-input" accept="image/*" hidden>
      </div>
      <div class="image-previews" id="image-previews"></div>
    </div>` : '';

  const otherProjects = state.projects.filter((p) => !p.archived && p.slug !== task.project);
  const moveOptions = otherProjects.map((p) => `<option value="${escapeAttr(p.slug)}">${escapeHTML(p.name)} (${escapeHTML(p.slug)})</option>`).join('');

  const html = `<form id="panel-form" class="panel-form" autocomplete="off">
    ${task.archived_at ? `<div class="panel-banner">${escapeHTML(t('taskArchivedBanner'))}</div>` : ''}
    <div class="panel-field">
      <label for="panel-title">${escapeHTML(t('panelTitle'))}</label>
      <input id="panel-title" type="text" value="${escapeAttr(task.title || '')}" autocomplete="off">
    </div>
    <div class="panel-row">
      <div class="panel-field">
        <label for="panel-status">${escapeHTML(t('status'))}</label>
        <select id="panel-status">${statusOptions}</select>
      </div>
      ${priorityHTML}
      ${dueHTML}
    </div>
    <div class="panel-flags">
      <label class="checkbox-label"><input id="panel-human" type="checkbox"${task.human ? ' checked' : ''}> ${escapeHTML(t('human'))}</label>
      ${task.archived_at ? `<span class="badge badge-archived">${escapeHTML(t('archived'))}</span>` : ''}
      ${task.escalated ? `<span class="badge badge-escalated">${escapeHTML(t('escalated'))}</span>` : ''}
      ${task.taken_by ? `<span class="badge">${escapeHTML(t('takenBy'))} ${escapeHTML(task.taken_by)}</span>` : ''}
      ${task.blocked ? `<span class="badge badge-blocked">${escapeHTML(t('blocked'))}</span>` : ''}
      ${task.claimed ? `<button type="button" id="panel-release-btn" class="btn btn-small">${escapeHTML(t('releaseClaim'))}</button>` : ''}
    </div>
    ${descriptionHTML}
    ${tagsHTML}
    ${urlHTML}
    ${waitsHTML}
    ${commentsHTML}
    ${imagesHTML}
    <div class="panel-section">
      <h3>${escapeHTML(t('moveToProject'))}</h3>
      <div class="move-project-row">
        <select id="panel-move-project">
          <option value="">${escapeHTML(otherProjects.length ? t('chooseProject') : t('groupNone'))}</option>
          ${moveOptions}
        </select>
        <button type="button" id="panel-move-btn" class="btn btn-small"${otherProjects.length ? '' : ' disabled'}>${escapeHTML(t('move'))}</button>
      </div>
    </div>
    <div class="panel-footer">
      <button type="button" id="panel-delete-btn" class="btn btn-small btn-danger">${escapeHTML(t('delete'))}</button>
      <button type="button" id="panel-archive-btn" class="btn btn-small">${escapeHTML(task.archived_at ? t('restore') : t('archive'))}</button>
      <span class="spacer"></span>
      <button type="button" id="panel-close-btn" class="btn">${escapeHTML(t('close'))}</button>
      <button type="submit" id="panel-save-btn" class="btn btn-primary">${escapeHTML(t('saveClose'))}</button>
    </div>
  </form>`;

  const bodyEl = $('panel-body');
  if (bodyEl) bodyEl.innerHTML = html;
  renderWaitsResults();
  renderImagePreviews();
}

function insertAtCursor(el, text) {
  const start = el.selectionStart != null ? el.selectionStart : el.value.length;
  const end = el.selectionEnd != null ? el.selectionEnd : el.value.length;
  const before = el.value.slice(0, start);
  const after = el.value.slice(end);
  const prefix = before && !before.endsWith('\n') ? '\n' : '';
  const suffix = after && !after.startsWith('\n') ? '\n' : '';
  el.value = before + prefix + text + suffix + after;
  const pos = (before + prefix + text).length;
  el.selectionStart = pos;
  el.selectionEnd = pos;
  el.focus();
}

function commitTagInput(focusAfter) {
  const input = $('tag-input');
  if (!input) return;
  const raw = input.value.trim();
  if (!raw) return;
  const parts = raw.split(',').map((s) => s.trim()).filter(Boolean);
  let changed = false;
  for (const tag of parts) {
    if (!state.panel.tags.includes(tag)) {
      state.panel.tags.push(tag);
      changed = true;
    }
  }
  input.value = '';
  if (changed) {
    markPanelDirty();
    renderTagsEditor(!!focusAfter);
  }
}

function commitPendingTagInput() {
  const input = $('tag-input');
  if (!input) return;
  const raw = input.value.trim();
  if (!raw) return;
  const parts = raw.split(',').map((s) => s.trim()).filter(Boolean);
  let changed = false;
  for (const tag of parts) {
    if (!state.panel.tags.includes(tag)) {
      state.panel.tags.push(tag);
      changed = true;
    }
  }
  input.value = '';
  if (changed) {
    markPanelDirty();
    renderTagsEditor(false);
  }
}

function addWaitRef(rawRef) {
  const ref = String(rawRef || '').trim();
  if (!ref) return;
  if (state.panel.waits.some((r) => String(r).toLowerCase() === ref.toLowerCase())) return;
  state.panel.waits.push(ref);
  state.panel.waitSearch = '';
  markPanelDirty();
  renderWaitsEditor();
  const input = $('waits-search');
  if (input) input.focus();
  renderWaitsResults();
}

function addWaitFromSearch() {
  const input = $('waits-search');
  if (!input) return;
  const raw = input.value.trim();
  if (!raw) return;
  const q = raw.toLowerCase();
  const selfRef = state.panel.detail ? String(state.panel.detail.task.ref).toLowerCase() : '';
  const selected = new Set(state.panel.waits.map((r) => String(r).toLowerCase()));
  const match = state.panel.projectTasks.find((candidate) => {
    const lr = String(candidate.ref || '').toLowerCase();
    if (lr === selfRef || selected.has(lr)) return false;
    return lr === q || String(candidate.title || '').toLowerCase().includes(q);
  });
  if (match) {
    addWaitRef(match.ref);
    return;
  }
  if (/^[^\s#]+#\d+$/.test(raw) || /^\d+$/.test(raw)) {
    addWaitRef(raw);
    return;
  }
  showToast(t('waitsOnSearchEmpty'), 'error');
}

function collectPanelPatch(fields, extra) {
  const detail = state.panel.detail;
  if (!detail || !detail.task) return {};
  const task = detail.task;
  const settings = state.settings;
  const only = Array.isArray(fields) && fields.length ? new Set(fields) : null;
  const want = (name) => !only || only.has(name);
  const patch = {};

  const titleEl = $('panel-title');
  if (want('title') && titleEl) {
    const val = titleEl.value.trim();
    if (val !== (task.title || '')) patch.title = val;
  }
  if (want('description') && !isHidden('description')) {
    const el = $('panel-description');
    if (el) {
      const val = el.value;
      if (val !== (task.description || '')) patch.description = val;
    }
  }
  if (want('tags') && !isHidden('tags')) {
    const orig = Array.isArray(task.tags) ? task.tags : [];
    if (JSON.stringify(state.panel.tags) !== JSON.stringify(orig)) {
      patch.tags = state.panel.tags.slice();
    }
  }
  if (want('url') && !isHidden('url')) {
    const el = $('panel-url');
    if (el) {
      const val = el.value.trim();
      if (val !== (task.url || '')) patch.url = val;
    }
  }
  if (want('priority') && settings.priority_enabled) {
    const el = $('panel-priority');
    if (el) {
      const orig = task.priority || '';
      const val = el.value;
      if (val !== orig) patch.priority = val;
    }
  }
  if (want('due_date')) {
    const el = $('panel-due');
    if (el) {
      const val = el.value.trim();
      if (val !== (task.due_date || '')) patch.due_date = val;
    }
  }
  if (want('human')) {
    const el = $('panel-human');
    if (el) {
      const val = !!el.checked;
      if (val !== !!task.human) patch.human = val;
    }
  }
  if (want('status')) {
    const el = $('panel-status');
    if (el) {
      const val = el.value;
      if (val !== task.status) patch.status = val;
    }
  }
  if (want('waits_on')) {
    const orig = Array.isArray(detail.waits_on)
      ? detail.waits_on
      : (Array.isArray(task.waits_on) ? task.waits_on : []);
    if (JSON.stringify(state.panel.waits) !== JSON.stringify(orig)) {
      patch.waits_on = state.panel.waits.slice();
    }
  }
  if (extra && typeof extra === 'object') Object.assign(patch, extra);
  return patch;
}

async function savePanel(opts) {
  opts = opts || {};
  if (!state.panel.open || !state.panel.detail) return false;
  const fields = opts.fields || null;
  if (!fields || fields.includes('tags')) commitPendingTagInput();
  const patch = collectPanelPatch(fields, opts.extra);
  if (Object.keys(patch).length === 0) {
    if (opts.close) closePanel();
    return true;
  }
  const ref = state.panel.ref;
  const btn = $('panel-save-btn');
  if (btn) btn.disabled = true;
  hidePanelError();
  try {
    const out = await api('/api/tasks/' + encodeURIComponent(ref), { method: 'PATCH', body: Object.assign({ force: true }, patch) });
    state.panel.dirty = false;
    if (opts.close) {
      closePanel();
      await refreshAfterTaskChange();
      if (opts.toast) showToast(opts.toast, 'ok');
      return true;
    }
    if (opts.stayOpen) {
      state.panel.ref = out.ref;
      state.panel.taskId = out.id;
      await reloadPanelDetail(true);
      await refreshAfterTaskChange();
      if (opts.toast) showToast(opts.toast, 'ok');
      return true;
    }
    return true;
  } catch (err) {
    showPanelError(err.message);
    showToast(err.message, 'error');
    return false;
  } finally {
    if (btn) btn.disabled = false;
  }
}

function saveAndClosePanel() {
  return savePanel({ close: true });
}

async function handlePanelEscape() {
  if (!state.panel.open) return;
  commitPendingTagInput();
  const patch = collectPanelPatch(['description', 'tags']);
  if (Object.keys(patch).length > 0) {
    await savePanel({ close: true, fields: ['description', 'tags'] });
  } else {
    closePanel();
  }
}

async function movePanelTask() {
  const select = $('panel-move-project');
  if (!select) return;
  const slug = select.value;
  if (!slug) {
    showToast(t('chooseProject'), 'error');
    return;
  }
  if (!state.panel.detail) return;
  if (slug === state.panel.detail.task.project) return;
  commitPendingTagInput();
  await savePanel({ close: false, stayOpen: true, toast: t('projectsMoved'), extra: { project: slug } });
}

async function togglePanelArchive() {
  if (!state.panel.open || !state.panel.detail) return;
  const task = state.panel.detail.task;
  const archive = !task.archived_at;
  commitPendingTagInput();
  const patch = collectPanelPatch(null, { archived: archive });
  hidePanelError();
  try {
    await api('/api/tasks/' + encodeURIComponent(state.panel.ref), { method: 'PATCH', body: Object.assign({ force: true }, patch) });
    state.panel.dirty = false;
    await reloadPanelDetail(true);
    await refreshAfterTaskChange();
    showToast(t(archive ? 'taskArchived' : 'taskRestored'), 'ok');
  } catch (err) {
    showPanelError(err.message);
    showToast(err.message, 'error');
  }
}

async function releasePanelClaim() {
  if (!state.panel.open || !state.panel.detail) return;
  hidePanelError();
  try {
    await api('/api/tasks/' + encodeURIComponent(state.panel.ref) + '/release', {
      method: 'POST',
      body: { force: true, agent: 'human' },
    });
    await reloadPanelDetail(true);
    await refreshAfterTaskChange();
    showToast(t('claimReleased'), 'ok');
  } catch (err) {
    showPanelError(err.message);
    showToast(err.message, 'error');
  }
}

async function deletePanelTask() {
  if (!state.panel.open || !state.panel.detail) return;
  const title = state.panel.detail.task.title;
  if (!window.confirm(t('confirmDeleteTask', { title }))) return;
  const ref = state.panel.ref;
  const id = state.panel.taskId;
  try {
    await api('/api/tasks/' + encodeURIComponent(ref), { method: 'DELETE' });
    closePanel();
    if (id != null) state.selectedIds.delete(id);
    renderBulkBar();
    await refreshAfterTaskChange();
    showToast(t('taskDeleted'), 'ok');
  } catch (err) {
    showPanelError(err.message);
    showToast(err.message, 'error');
  }
}

async function addCommentFromPanel() {
  if (isHidden('comments')) return;
  const input = $('comment-input');
  if (!input) return;
  const body = input.value.trim();
  if (!body) {
    showPanelError(t('commentPlaceholder'));
    input.focus();
    return;
  }
  const btn = $('comment-add-btn');
  if (btn) btn.disabled = true;
  hidePanelError();
  try {
    const comment = await api('/api/tasks/' + encodeURIComponent(state.panel.ref) + '/comments', {
      method: 'POST',
      body: { body },
    });
    input.value = '';
    if (state.panel.detail) {
      if (!Array.isArray(state.panel.detail.comments)) state.panel.detail.comments = [];
      state.panel.detail.comments.push(comment);
      if (state.panel.detail.task) state.panel.detail.task.comments = state.panel.detail.comments.length;
      const countEl = $('comments-count');
      if (countEl) countEl.textContent = String(state.panel.detail.comments.length);
      renderCommentsList(state.panel.detail.comments);
    }
    showToast(t('commentAdded'), 'ok');
    await refreshAfterTaskChange();
  } catch (err) {
    showPanelError(err.message);
    showToast(err.message, 'error');
  } finally {
    if (btn) btn.disabled = false;
  }
}

function extractFiles(dataTransfer) {
  if (!dataTransfer) return [];
  const out = [];
  if (dataTransfer.files && dataTransfer.files.length) {
    for (const f of dataTransfer.files) out.push(f);
    return out;
  }
  if (dataTransfer.items) {
    for (const item of dataTransfer.items) {
      if (item.kind === 'file') {
        const f = item.getAsFile();
        if (f) out.push(f);
      }
    }
  }
  return out;
}

async function uploadImageFile(file) {
  if (!state.panel.open || !state.panel.ref || !file) return;
  if (isHidden('images')) {
    showToast(t('errorImagesHidden'), 'error');
    return;
  }
  const fd = new FormData();
  const name = file.name || ('image-' + Date.now() + '.png');
  try {
    fd.append('file', file, name);
  } catch (_) {
    fd.append('file', file);
  }
  try {
    const data = await api('/api/tasks/' + encodeURIComponent(state.panel.ref) + '/images', {
      method: 'POST',
      body: fd,
    });
    const url = data && data.url ? String(data.url) : '';
    const filename = data && data.filename ? String(data.filename) : name;
    if (!url) throw new Error(t('errorGeneric'));
    state.panel.uploadedImages.push({ url, filename });
    const markdown = `![${filename}](${url})`;
    const active = document.activeElement;
    const commentEl = $('comment-input');
    if (active && active.id === 'comment-input' && commentEl) {
      insertAtCursor(commentEl, markdown);
    } else {
      const descEl = $('panel-description');
      if (descEl && !isHidden('description')) {
        insertAtCursor(descEl, markdown);
        markPanelDirty();
        const prev = $('description-preview');
        if (prev) prev.innerHTML = renderMarkdown(descEl.value, { imagesVisible: true });
      } else if (commentEl && !isHidden('comments')) {
        insertAtCursor(commentEl, markdown);
      }
    }
    if (state.panel.detail && state.panel.detail.task) {
      state.panel.detail.task.images = Number(state.panel.detail.task.images || 0) + 1;
      const heading = document.querySelector('#images-section h3');
      if (heading) heading.textContent = `${t('images')} (${state.panel.detail.task.images})`;
    }
    renderImagePreviews();
    showToast(t('imageUploaded'), 'ok');
  } catch (err) {
    showPanelError(err.message);
    showToast(err.message, 'error');
  }
}

/* ---- Settings view ---- */

function hiddenLabelKey(prop) {
  switch (prop) {
    case 'description': return 'hideDescription';
    case 'tags': return 'hideTags';
    case 'url': return 'hideUrl';
    case 'comments': return 'hideComments';
    case 'images': return 'hideImages';
    default: return prop;
  }
}

function renderSettings() {
  const el = $('settings-view');
  if (!el) return;
  const s = state.settings;
  const hidden = new Set((s.hidden_properties || []).map((p) => String(p).toLowerCase()));
  const hiddenInputs = HIDDEN_PROPS.map((prop) => `<label class="settings-check">
    <input type="checkbox" data-hidden-prop="${escapeAttr(prop)}"${hidden.has(prop) ? ' checked' : ''}>
    <span><strong>${escapeHTML(t(hiddenLabelKey(prop)))}</strong></span>
  </label>`).join('');
  el.innerHTML = `<div class="settings-page">
    <header class="settings-head">
      <h2>${escapeHTML(t('settingsTitle'))}</h2>
      <button type="button" class="btn" id="settings-back-btn">${escapeHTML(t('backToBoard'))}</button>
    </header>
    <section class="settings-card" id="settings-columns">
      <h3>${escapeHTML(t('columnsSection'))}</h3>
      <label class="settings-check">
        <input type="checkbox" data-setting-toggle="backlog_enabled"${s.backlog_enabled ? ' checked' : ''}>
        <span><strong>${escapeHTML(t('backlogToggle'))}</strong><span class="hint">${escapeHTML(t('backlogHint'))}</span></span>
      </label>
      <label class="settings-check">
        <input type="checkbox" data-setting-toggle="closed_enabled"${s.closed_enabled ? ' checked' : ''}>
        <span><strong>${escapeHTML(t('closedToggle'))}</strong><span class="hint">${escapeHTML(t('closedHint'))}</span></span>
      </label>
      <label class="settings-check">
        <input type="checkbox" data-setting-toggle="priority_enabled"${s.priority_enabled ? ' checked' : ''}>
        <span><strong>${escapeHTML(t('priorityToggle'))}</strong><span class="hint">${escapeHTML(t('priorityHint'))}</span></span>
      </label>
    </section>
    <section class="settings-card" id="settings-visibility">
      <h3>${escapeHTML(t('visibilitySection'))}</h3>
      <p class="hint">${escapeHTML(t('visibilityHint'))}</p>
      ${hiddenInputs}
    </section>
    <section class="settings-card" id="settings-appearance">
      <h3>${escapeHTML(t('appearanceSection'))}</h3>
      <div class="settings-row">
        <div class="settings-row-main"><strong>${escapeHTML(t('theme'))}</strong></div>
        <select id="settings-theme">
          <option value="system"${s.theme === 'system' ? ' selected' : ''}>${escapeHTML(t('themeSystem'))}</option>
          <option value="light"${s.theme === 'light' ? ' selected' : ''}>${escapeHTML(t('themeLight'))}</option>
          <option value="dark"${s.theme === 'dark' ? ' selected' : ''}>${escapeHTML(t('themeDark'))}</option>
        </select>
      </div>
      <div class="settings-row">
        <div class="settings-row-main"><strong>${escapeHTML(t('language'))}</strong></div>
        <select id="settings-language">
          <option value="en"${s.language === 'en' ? ' selected' : ''}>${escapeHTML(t('languageEn'))}</option>
          <option value="zh"${s.language === 'zh' ? ' selected' : ''}>${escapeHTML(t('languageZh'))}</option>
        </select>
      </div>
      <p class="hint">${escapeHTML(t('deferredNote'))}</p>
    </section>
    <section class="settings-card" id="settings-events">
      <h3>${escapeHTML(t('eventsSection'))}</h3>
      <div class="settings-row">
        <div class="settings-row-main"><strong>${escapeHTML(t('eventsRetention'))}</strong><span class="hint">${escapeHTML(t('eventsRetentionHint'))}</span></div>
        <div class="settings-inline">
          <input type="number" id="settings-retention" min="1" step="1" value="${escapeAttr(String(s.events_retention || 1000))}">
          <button type="button" class="btn btn-small" id="settings-retention-save">${escapeHTML(t('eventsRetentionSave'))}</button>
        </div>
      </div>
    </section>
    <section class="settings-card" id="whats-new">
      <h3>${escapeHTML(t('whatsNewSection'))}</h3>
      <ul class="settings-list">
        <li>${escapeHTML(t('whatsNew1'))}</li>
        <li>${escapeHTML(t('whatsNew2'))}</li>
        <li>${escapeHTML(t('whatsNew3'))}</li>
        <li>${escapeHTML(t('whatsNew4'))}</li>
        <li>${escapeHTML(t('whatsNew5'))}</li>
      </ul>
    </section>
    <section class="settings-card" id="about">
      <h3>${escapeHTML(t('aboutSection'))}</h3>
      <p>${escapeHTML(t('aboutBody'))}</p>
      <p>${escapeHTML(t('aboutTrust'))}</p>
      <p><a href="/api-docs" target="_blank" rel="noopener noreferrer">${escapeHTML(t('aboutDocs'))}</a> · ${escapeHTML(t('aboutMCP'))}: <code>/mcp</code></p>
      <p class="hint">${escapeHTML(t('aboutDiverged'))}</p>
    </section>
  </div>`;
}

let settingsPatchChain = Promise.resolve();

function patchSettings(patch) {
  const run = settingsPatchChain.then(() => applySettingsPatch(patch));
  settingsPatchChain = run.catch(() => {});
  return run;
}

function enqueueHiddenPropertyChange(prop, checked) {
  const run = settingsPatchChain.then(async () => {
    const current = new Set((state.settings.hidden_properties || []).map((p) => String(p).toLowerCase()));
    if (checked) current.add(prop);
    else current.delete(prop);
    const props = HIDDEN_PROPS.filter((p) => current.has(p));
    await applySettingsPatch({ hidden_properties: props });
  });
  settingsPatchChain = run.catch(() => {});
  return run;
}

function refreshSettingsFromServer() {
  const run = settingsPatchChain.then(async () => {
    try {
      const settings = await api('/api/settings');
      state.settings = normalizeSettings(settings);
      applyTheme();
      applyI18n();
      renderSidebar();
      renderTopbar();
      renderSettings();
    } catch (err) {
      showToast(err.message, 'error');
    }
  });
  settingsPatchChain = run.catch(() => {});
  return run;
}

async function applySettingsPatch(patch) {
  try {
    const updated = await api('/api/settings', { method: 'PATCH', body: patch });
    state.settings = normalizeSettings(updated);
    applyTheme();
    applyI18n();
    renderSidebar();
    renderTopbar();
    renderSettings();
    await refreshAfterTaskChange();
    if (state.panel.open && !state.panel.dirty) await reloadPanelDetail(true);
    showToast(t('settingsSaved'), 'ok');
  } catch (err) {
    showToast(err.message, 'error');
    renderSettings();
    if (state.view === 'board') renderBoard();
    else if (state.view === 'list') renderList();
  }
}

/* ---- Global search ---- */

function openSearch() {
  state.search.open = true;
  const overlay = $('search-overlay');
  const input = $('search-input');
  if (overlay) overlay.classList.remove('hidden');
  if (input) {
    input.value = state.search.query || '';
    input.focus();
    input.select();
  }
  renderSearchResults();
  if (state.search.query && state.search.query.trim()) runSearch();
}

function closeSearch() {
  state.search.open = false;
  state.search.token++;
  const overlay = $('search-overlay');
  if (overlay) overlay.classList.add('hidden');
}

function renderSearchResults() {
  const el = $('search-results');
  if (!el) return;
  if (!state.search.query.trim()) {
    el.innerHTML = `<div class="search-hint">${escapeHTML(t('searchHint'))}</div>`;
    return;
  }
  if (!state.search.results.length) {
    el.innerHTML = `<div class="search-empty">${escapeHTML(t('searchEmpty'))}</div>`;
    return;
  }
  el.innerHTML = state.search.results.map((task, idx) => `<button type="button" class="search-result${idx === state.search.selected ? ' selected' : ''}" data-search-index="${idx}">
    <span class="badge">${escapeHTML(statusLabel(task.status))}</span>
    <span class="search-result-main">
      <span class="search-result-title">${escapeHTML(task.title)}</span>
      <span class="search-result-meta">${escapeHTML(task.project)} · ${escapeHTML(task.ref)}${task.priority ? ' · ' + escapeHTML(task.priority) : ''}</span>
    </span>
    ${task.human ? `<span class="badge badge-human">${escapeHTML(t('human'))}</span>` : ''}
    ${task.escalated ? `<span class="badge badge-escalated">${escapeHTML(t('escalated'))}</span>` : ''}
  </button>`).join('');
}

async function runSearch() {
  const resultsEl = $('search-results');
  if (!resultsEl) return;
  const query = state.search.query.trim();
  const token = ++state.search.token;
  if (!query) {
    state.search.results = [];
    renderSearchResults();
    return;
  }
  resultsEl.innerHTML = `<div class="search-hint">${escapeHTML(t('searchOpening'))}</div>`;
  try {
    const data = await api('/api/board?done=all&q=' + encodeURIComponent(query));
    if (token !== state.search.token) return;
    state.search.results = Array.isArray(data.tasks) ? data.tasks : [];
    state.search.selected = 0;
    renderSearchResults();
  } catch (err) {
    if (token !== state.search.token) return;
    state.search.results = [];
    resultsEl.innerHTML = `<div class="search-empty">${escapeHTML(err.message)}</div>`;
  }
}

async function openSearchResult(index) {
  const task = state.search.results[index];
  if (!task) return;
  closeSearch();
  if (state.view === 'home') {
    await openTaskPanel(task.ref);
    return;
  }
  if (state.view === 'overview') {
    if (state.activeProject !== task.project) {
      state.activeProject = task.project;
      saveActiveProject();
      state.selectedIds.clear();
      state.selectionAnchor = null;
      if (state.panel.open) closePanel();
      await loadProjects();
      renderSidebar();
      renderTopbar();
      await loadOverview();
    }
    await openTaskPanel(task.ref);
    return;
  }
  if (state.activeProject !== task.project) {
    state.activeProject = task.project;
    saveActiveProject();
    state.selectedIds.clear();
    state.selectionAnchor = null;
    if (state.panel.open) closePanel();
    await loadProjects();
    renderSidebar();
    renderTopbar();
    if (state.view === 'settings') setView('board');
    await loadBoard();
  } else if (state.view === 'settings') {
    setView('board');
  }
  await openTaskPanel(task.ref);
}

/* ---- Cross-project Home ---- */

let homeRequestSeq = 0;

function homeDateLimit(days) {
  const d = new Date();
  d.setDate(d.getDate() + days);
  return localDateKey(d);
}

function taskOverdue(task, today) {
  return !!task.due_date && task.due_date < today && task.status !== 'done' && task.status !== 'closed';
}

function homeCompareTasks(a, b) {
  const ad = a.due_date || '9999-12-31';
  const bd = b.due_date || '9999-12-31';
  if (ad !== bd) return ad < bd ? -1 : 1;
  const pr = priorityRank(a.priority) - priorityRank(b.priority);
  if (pr !== 0) return pr;
  const au = Date.parse(a.updated_at || '') || 0;
  const bu = Date.parse(b.updated_at || '') || 0;
  if (au !== bu) return bu - au;
  return (a.id || 0) - (b.id || 0);
}

function homeTaskRowHTML(task, refMap) {
  const waiting = isWaitingTask(task, refMap);
  const badges = [];
  if (state.settings.priority_enabled && task.priority) {
    badges.push(`<span class="badge badge-priority">${escapeHTML(task.priority)}</span>`);
  }
  const due = dueBadgeHTML(task);
  if (due) badges.push(due);
  if (task.archived_at) badges.push(`<span class="badge badge-archived">${escapeHTML(t('archived'))}</span>`);
  if (task.blocked) badges.push(`<span class="badge badge-blocked">${escapeHTML(t('blocked'))}</span>`);
  if (task.human) badges.push(`<span class="badge badge-human">${escapeHTML(t('human'))}</span>`);
  if (task.escalated) badges.push(`<span class="badge badge-escalated">${escapeHTML(t('escalated'))}</span>`);
  if (waiting) badges.push(`<span class="badge">${escapeHTML(t('waitingOn'))}</span>`);
  if (task.taken_by) {
    badges.push(`<span class="badge">${escapeHTML(t('takenBy'))} ${escapeHTML(task.taken_by)}</span>`);
  }
  const project = state.projects.find((p) => p.slug === task.project);
  const projectName = project && project.name ? project.name : task.project;
  return `<button type="button" class="home-task${waiting ? ' waiting' : ''}${task.human ? ' is-human' : ''}" data-task-ref="${escapeAttr(task.ref)}">
    <span class="home-task-main">
      <span class="home-task-title">${escapeHTML(task.title)}</span>
      <span class="home-task-meta">
        <span class="home-project">${escapeHTML(projectName)}</span>
        <span class="task-ref">${escapeHTML(task.ref)}</span>
        <span class="badge">${escapeHTML(statusLabel(task.status))}</span>
        ${badges.join('')}
      </span>
    </span>
  </button>`;
}

function homeSectionHTML(titleKey, tasks, refMap) {
  if (!tasks.length) return '';
  return `<section class="home-section">
    <h2>${escapeHTML(t(titleKey))} <span class="muted">(${tasks.length})</span></h2>
    <div class="home-list">${tasks.map((task) => homeTaskRowHTML(task, refMap)).join('')}</div>
  </section>`;
}

function renderHome() {
  const el = $('home-view');
  if (!el) return;
  if (!state.projects.length) {
    el.innerHTML = `<div class="home-empty">
      <h2>${escapeHTML(t('noProjectsTitle'))}</h2>
      <p>${escapeHTML(t('noProjectsBody'))}</p>
    </div>`;
    return;
  }
  const refMap = buildTaskRefMap(state.homeTasks);
  const open = state.homeTasks
    .filter((task) => task.status !== 'done' && task.status !== 'closed')
    .filter((task) => !state.humanOnly || task.human);
  if (!open.length) {
    el.innerHTML = `<div class="home-empty">${escapeHTML(state.filterQuery.trim() ? t('homeEmptyFiltered') : t('homeEmpty'))}</div>`;
    return;
  }

  const today = localDateKey(new Date());
  const week = homeDateLimit(7);
  const needsAttention = (task) => !!task.human || !!task.escalated || !!task.blocked ||
    taskOverdue(task, today) || isWaitingTask(task, refMap);

  const remaining = open.slice().sort(homeCompareTasks);
  const take = (predicate) => {
    const picked = remaining.filter(predicate);
    const pickedIds = new Set(picked.map((task) => task.id));
    for (let i = remaining.length - 1; i >= 0; i--) {
      if (pickedIds.has(remaining[i].id)) remaining.splice(i, 1);
    }
    return picked;
  };
  const needs = take(needsAttention);
  const inProgress = take((task) => task.status === 'doing' || task.status === 'review');
  const upcoming = take((task) => !!task.due_date && task.due_date >= today);
  const other = remaining;

  const counts = [
    { key: 'homeNeedsYou', n: open.filter(needsAttention).length, alert: true },
    { key: 'homeInProgress', n: open.filter((task) => task.status === 'doing' || task.status === 'review').length },
    { key: 'homeBlocked', n: open.filter((task) => task.blocked).length, alert: true },
    { key: 'homeOverdue', n: open.filter((task) => taskOverdue(task, today)).length, alert: true },
    { key: 'homeDueWeek', n: open.filter((task) => !!task.due_date && task.due_date >= today && task.due_date <= week).length },
  ];
  const countsHTML = `<div class="home-counts">${counts.map((c) =>
    `<div class="home-count${c.alert && c.n > 0 ? ' home-count-alert' : ''}"><strong>${c.n}</strong><span>${escapeHTML(t(c.key))}</span></div>`
  ).join('')}</div>`;

  let otherHTML = '';
  if (other.length) {
    const groups = new Map();
    for (const task of other) {
      if (!groups.has(task.project)) groups.set(task.project, []);
      groups.get(task.project).push(task);
    }
    const order = state.projects.map((p) => p.slug).filter((slug) => groups.has(slug));
    for (const slug of groups.keys()) {
      if (!order.includes(slug)) order.push(slug);
    }
    const rows = order.map((slug) => {
      const project = state.projects.find((p) => p.slug === slug);
      const label = project && project.name ? `${project.name} (${slug})` : slug;
      const tasks = groups.get(slug).slice().sort(homeCompareTasks);
      return `<div class="home-group-head">${escapeHTML(label)} <span class="muted">(${tasks.length})</span></div>
        ${tasks.map((task) => homeTaskRowHTML(task, refMap)).join('')}`;
    }).join('');
    otherHTML = `<section class="home-section">
      <h2>${escapeHTML(t('homeOther'))} <span class="muted">(${other.length})</span></h2>
      <div class="home-list">${rows}</div>
    </section>`;
  }

  el.innerHTML = `<div class="home-inner">
    ${countsHTML}
    ${homeSectionHTML('homeNeedsAttention', needs, refMap)}
    ${homeSectionHTML('homeInProgress', inProgress, refMap)}
    ${homeSectionHTML('homeUpcoming', upcoming, refMap)}
    ${otherHTML}
  </div>`;
}

async function loadHome() {
  const seq = ++homeRequestSeq;
  const q = state.filterQuery.trim();
  let path = '/api/board?done=all';
  if (q) path += '&q=' + encodeURIComponent(q);
  try {
    const data = await api(path);
    if (seq !== homeRequestSeq) return;
    const archivedProjects = new Set(state.projects.filter((p) => p.archived).map((p) => p.slug));
    state.homeTasks = (Array.isArray(data.tasks) ? data.tasks : [])
      .filter((task) => !archivedProjects.has(task.project) && !task.archived_at);
    hideFilterError();
    renderHome();
  } catch (err) {
    if (seq !== homeRequestSeq) return;
    state.homeTasks = [];
    if (err && err.status === 400) showFilterError(err.message);
    else showToast(err.message, 'error');
    renderHome();
  }
}

async function openHome() {
  hideProjectMenu();
  state.activeProject = null;
  state.selectedIds.clear();
  state.selectionAnchor = null;
  state.quickAdd = null;
  if (state.panel.open) closePanel();
  setView('home');
  await loadHome();
  closeSidebar();
}

let overviewRequestSeq = 0;

function renderOverview() {
  const el = $('overview-view');
  if (!el) return;
  const project = activeProjectObj();
  if (!project) {
    el.innerHTML = `<div class="home-empty">${escapeHTML(state.projects.length ? t('selectProject') : t('noProjectsTitle'))}</div>`;
    return;
  }
  const refMap = buildTaskRefMap(state.overviewTasks);
  const bannerHTML = project.archived
    ? `<div class="panel-banner">${escapeHTML(t('archivedBanner'))}</div>`
    : '';
  const all = state.overviewTasks.filter((task) => !state.humanOnly || task.human);
  if (!all.length) {
    const filtered = !!state.filterQuery.trim() || state.humanOnly;
    el.innerHTML = `<div class="home-inner">${bannerHTML}<div class="home-empty">${escapeHTML(filtered ? t('overviewEmptyFiltered') : t('overviewEmpty'))}</div></div>`;
    return;
  }
  const today = localDateKey(new Date());
  const week = homeDateLimit(7);
  const open = all.filter((task) => task.status !== 'done' && task.status !== 'closed');
  const needsAttention = (task) => !!task.human || !!task.escalated || !!task.blocked ||
    taskOverdue(task, today) || isWaitingTask(task, refMap);
  const doneCutoff = Date.now() - 7 * 86400000;
  const doneRecent = all.filter((task) =>
    (task.status === 'done' || task.status === 'closed') &&
    (Date.parse(task.done_at || task.updated_at || '') || 0) >= doneCutoff
  );

  const remaining = open.slice().sort(homeCompareTasks);
  const take = (predicate) => {
    const picked = remaining.filter(predicate);
    const pickedIds = new Set(picked.map((task) => task.id));
    for (let i = remaining.length - 1; i >= 0; i--) {
      if (pickedIds.has(remaining[i].id)) remaining.splice(i, 1);
    }
    return picked;
  };
  const needs = take(needsAttention);
  const inProgress = open
    .filter((task) => task.status === 'doing' || task.status === 'review')
    .sort(homeCompareTasks);
  for (let i = remaining.length - 1; i >= 0; i--) {
    if (remaining[i].status === 'doing' || remaining[i].status === 'review') remaining.splice(i, 1);
  }
  const upcoming = take((task) => !!task.due_date && task.due_date >= today);
  const other = remaining;

  const counts = [
    { key: 'overviewOpen', n: open.length },
    { key: 'overviewDoing', n: open.filter((task) => task.status === 'doing').length },
    { key: 'overviewReview', n: open.filter((task) => task.status === 'review').length },
    { key: 'overviewDoneRecent', n: doneRecent.length },
    { key: 'homeOverdue', n: open.filter((task) => taskOverdue(task, today)).length, alert: true },
    { key: 'homeDueWeek', n: open.filter((task) => !!task.due_date && task.due_date >= today && task.due_date <= week).length },
    { key: 'homeBlocked', n: open.filter((task) => task.blocked).length, alert: true },
    { key: 'overviewWaiting', n: open.filter((task) => isWaitingTask(task, refMap)).length, alert: true },
    { key: 'overviewNeedsHuman', n: open.filter((task) => !!task.human || !!task.escalated).length },
  ];
  const countsHTML = `<div class="home-counts">${counts.map((c) =>
    `<div class="home-count${c.alert && c.n > 0 ? ' home-count-alert' : ''}"><strong>${c.n}</strong><span>${escapeHTML(t(c.key))}</span></div>`
  ).join('')}</div>`;

  let recentHTML = '';
  if (other.length) {
    const groups = new Map();
    for (const task of other) {
      if (!groups.has(task.status)) groups.set(task.status, []);
      groups.get(task.status).push(task);
    }
    const order = enabledColumns().map((col) => col.status).filter((status) => groups.has(status));
    for (const status of groups.keys()) {
      if (!order.includes(status)) order.push(status);
    }
    const rows = order.map((status) => {
      const tasks = groups.get(status).slice().sort((a, b) => {
        const au = Date.parse(a.updated_at || '') || 0;
        const bu = Date.parse(b.updated_at || '') || 0;
        if (au !== bu) return bu - au;
        return (b.id || 0) - (a.id || 0);
      });
      return `<div class="home-group-head">${escapeHTML(statusLabel(status))} <span class="muted">(${tasks.length})</span></div>
        ${tasks.map((task) => homeTaskRowHTML(task, refMap)).join('')}`;
    }).join('');
    recentHTML = `<section class="home-section">
      <h2>${escapeHTML(t('overviewRecentlyUpdated'))} <span class="muted">(${other.length})</span></h2>
      <div class="home-list">${rows}</div>
    </section>`;
  }

  el.innerHTML = `<div class="home-inner">
    ${bannerHTML}
    ${countsHTML}
    ${homeSectionHTML('homeNeedsAttention', needs, refMap)}
    ${homeSectionHTML('homeInProgress', inProgress, refMap)}
    ${homeSectionHTML('homeUpcoming', upcoming, refMap)}
    ${recentHTML}
  </div>`;
}

async function loadOverview() {
  const seq = ++overviewRequestSeq;
  const project = activeProjectObj();
  if (!project) {
    state.overviewTasks = [];
    renderOverview();
    return;
  }
  const q = state.filterQuery.trim();
  let path = '/api/board?done=all&project=' + encodeURIComponent(project.slug);
  if (q) path += '&q=' + encodeURIComponent(q);
  try {
    const data = await api(path);
    if (seq !== overviewRequestSeq) return;
    state.overviewTasks = Array.isArray(data.tasks) ? data.tasks : [];
    hideFilterError();
    renderOverview();
  } catch (err) {
    if (seq !== overviewRequestSeq) return;
    state.overviewTasks = [];
    if (err && err.status === 400) showFilterError(err.message);
    else showToast(err.message, 'error');
    renderOverview();
  }
}

async function refreshAfterTaskChange() {
  if (state.view === 'home') await loadHome();
  else if (state.view === 'overview') await loadOverview();
  else if (state.view === 'board' || state.view === 'list') await loadBoard();
}

/* ---- View switching ---- */

function setView(view) {
  state.view = view;
  const homeEl = $('home-view');
  const overviewEl = $('overview-view');
  const boardEl = $('board');
  const listEl = $('list-view');
  const settingsEl = $('settings-view');
  if (homeEl) homeEl.classList.toggle('hidden', view !== 'home');
  if (overviewEl) overviewEl.classList.toggle('hidden', view !== 'overview');
  if (boardEl) boardEl.classList.toggle('hidden', view !== 'board');
  if (listEl) listEl.classList.toggle('hidden', view !== 'list');
  if (settingsEl) settingsEl.classList.toggle('hidden', view !== 'settings');
  renderSidebar();
  renderTopbar();
  if (view === 'settings') {
    renderSettings();
  } else if (view === 'home') {
    updateSidebarActive('sidebar-home');
    renderHome();
  } else if (view === 'overview') {
    updateSidebarActive(null);
    renderOverview();
  } else {
    updateSidebarActive(null);
    if (view === 'board') renderBoard();
    else renderList();
  }
}

async function returnFromSettings() {
  const returnView = state.settingsReturnView || 'board';
  if (returnView === 'home' || !state.activeProject) {
    await openHome();
    return;
  }
  if (returnView === 'overview') {
    setView('overview');
    await loadOverview();
    return;
  }
  if (returnView === 'list') {
    setView('list');
    await loadBoard();
    return;
  }
  setView('board');
  await loadBoard();
}

function openSettingsSection(sectionId, buttonId) {
  if (state.view !== 'settings') state.settingsReturnView = state.view;
  state.selectedIds.clear();
  state.selectionAnchor = null;
  renderBulkBar();
  setView('settings');
  updateSidebarActive(buttonId || 'sidebar-settings');
  const container = $('settings-view');
  if (sectionId) {
    const target = $(sectionId);
    if (target && target.scrollIntoView) target.scrollIntoView({ behavior: 'smooth', block: 'start' });
  } else if (container) {
    container.scrollTop = 0;
  }
}

/* ---- Board loading ---- */

let boardRequestSeq = 0;

async function loadBoard() {
  const seq = ++boardRequestSeq;
  const project = activeProjectObj();
  if (!project) {
    state.boardTasks = [];
    renderBoard();
    renderList();
    return;
  }
  const q = state.filterQuery.trim();
  const qParts = [];
  if (q) qParts.push(q);
  if (state.archivedOnly) qParts.push('is:archived');
  const fullQuery = qParts.join(' ');
  let path = '/api/board?done=all&project=' + encodeURIComponent(project.slug);
  if (fullQuery) path += '&q=' + encodeURIComponent(fullQuery);
  try {
    const data = await api(path);
    if (seq !== boardRequestSeq) return;
    state.boardTasks = Array.isArray(data.tasks) ? data.tasks : [];
    hideFilterError();
    renderBoard();
    renderList();
    renderBulkBar();
  } catch (err) {
    if (seq !== boardRequestSeq) return;
    if (err && err.status === 400) {
      showFilterError(err.message);
    } else {
      showToast(err.message, 'error');
    }
    renderBoard();
    renderList();
  }
}

/* ---- Live events long-poll ---- */

async function fullRefresh() {
  try {
    const results = await Promise.all([api('/api/settings'), api('/api/projects')]);
    state.settings = normalizeSettings(results[0]);
    state.projects = Array.isArray(results[1].projects) ? results[1].projects : [];
    ensureActiveProject();
    applyTheme();
    applyI18n();
    renderSidebar();
    renderTopbar();
    renderSettings();
    if (state.view === 'home') await loadHome();
    else if (state.view === 'overview') await loadOverview();
    else await loadBoard();
    if (state.panel.open) {
      if (!state.panel.dirty) await reloadPanelDetail(true);
      else showToast(t('taskChangedElsewhere'));
    }
  } catch (err) {
    showToast(err.message, 'error');
  }
}

async function handleEvents(events) {
  let needSettings = false;
  let needProjects = false;
  let needBoard = false;
  let needHome = false;
  let panelDeleted = false;
  let panelChanged = false;
  const activeSlug = state.activeProject;
  const isHome = state.view === 'home';
  const isOverview = state.view === 'overview';
  for (const ev of events) {
    if (!ev || !ev.kind) continue;
    if (ev.kind === 'settings.updated') {
      needSettings = true;
      needBoard = true;
      if (isHome) needHome = true;
      continue;
    }
    if (ev.kind.startsWith('project.')) {
      needProjects = true;
      if (isHome) needHome = true;
      if ((ev.kind === 'project.archived' || ev.kind === 'project.restored' || ev.kind === 'project.updated') && ev.project === activeSlug) {
        needBoard = true;
      }
      continue;
    }
    if (ev.kind.startsWith('task.') || ev.kind === 'comment.added') {
      const projects = new Set([ev.project, ev.from_project, ev.to_project].filter(Boolean));
      if (!projects.size || projects.has(activeSlug)) needBoard = true;
      if (isHome) needHome = true;
      if (state.panel.open && ev.task && ev.task === state.panel.ref) {
        if (ev.kind === 'task.deleted') panelDeleted = true;
        else panelChanged = true;
      }
    }
  }
  if (needSettings) {
    await refreshSettingsFromServer();
  }
  if (needProjects) await loadProjects();
  if (isHome) {
    if (needHome || needBoard) await loadHome();
  } else if (isOverview) {
    if (needBoard || needProjects) await loadOverview();
  } else if (needBoard) {
    await loadBoard();
  }
  if (state.panel.open) {
    if (panelDeleted) {
      closePanel();
      showToast(t('taskDeleted'));
    } else if (panelChanged) {
      if (!state.panel.dirty) await reloadPanelDetail(true);
      else showToast(t('taskChangedElsewhere'));
    } else if (needSettings && !state.panel.dirty) {
      await reloadPanelDetail(true);
    }
  }
}

async function pollEvents() {
  while (!state.pollingStopped) {
    try {
      const params = new URLSearchParams();
      if (state.eventCursor) params.set('since', state.eventCursor);
      params.set('wait', '25');
      const controller = new AbortController();
      state.pollAbort = controller;
      const data = await api('/api/events?' + params.toString(), { signal: controller.signal });
      state.pollAbort = null;
      if (state.pollingStopped) break;
      if (data && typeof data.last === 'string' && data.last) state.eventCursor = data.last;
      if (data && data.reset) {
        await fullRefresh();
      } else if (data && Array.isArray(data.events) && data.events.length) {
        await handleEvents(data.events);
      }
    } catch (err) {
      state.pollAbort = null;
      if (state.pollingStopped) break;
      if (err && err.name === 'AbortError') break;
      await delay(2000);
    }
  }
}

/* ---- Event binding ---- */

function bindEvents() {
  const brand = $('brand-link');
  if (brand) {
    brand.addEventListener('click', async (e) => {
      e.preventDefault();
      if (state.view === 'settings') await returnFromSettings();
      closeSidebar();
    });
  }

  const sidebarToggle = $('sidebar-toggle');
  if (sidebarToggle) {
    sidebarToggle.addEventListener('click', () => {
      const app = $('app');
      setSidebarOpen(!(app && app.classList.contains('sidebar-open')));
    });
  }
  const sidebarBackdrop = $('sidebar-backdrop');
  if (sidebarBackdrop) sidebarBackdrop.addEventListener('click', closeSidebar);

  const newProjectBtn = $('new-project-btn');
  if (newProjectBtn) newProjectBtn.addEventListener('click', openNewProjectForm);
  const newProjectForm = $('new-project-form');
  if (newProjectForm) {
    newProjectForm.addEventListener('submit', async (e) => {
      e.preventDefault();
      const input = $('new-project-name');
      const name = input ? input.value.trim() : '';
      if (!name) {
        if (input) input.focus();
        return;
      }
      try {
        const project = await api('/api/projects', { method: 'POST', body: { name } });
        if (input) input.value = '';
        newProjectForm.classList.add('hidden');
        showToast(t('projectCreated'), 'ok');
        if (project && project.slug) {
          state.activeProject = project.slug;
          saveActiveProject();
        }
        await loadProjects();
        renderSidebar();
        await loadBoard();
        setView('board');
        closeSidebar();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });
  }
  const newProjectCancel = $('new-project-cancel');
  if (newProjectCancel) {
    newProjectCancel.addEventListener('click', () => {
      if (newProjectForm) newProjectForm.classList.add('hidden');
    });
  }
  const newProjectName = $('new-project-name');
  if (newProjectName) {
    newProjectName.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        if (newProjectForm) newProjectForm.classList.add('hidden');
      }
    });
  }

  for (const id of ['project-list', 'archived-list']) {
    const list = $(id);
    if (!list) continue;
    list.addEventListener('click', (e) => {
      const menuBtn = e.target.closest('.project-menu-btn');
      if (menuBtn) {
        e.stopPropagation();
        openProjectMenu(menuBtn.dataset.slug, menuBtn);
        return;
      }
      const selectBtn = e.target.closest('.project-select');
      if (selectBtn) {
        selectProject(selectBtn.dataset.slug);
      }
    });
  }

  const projectList = $('project-list');
  if (projectList) {
    projectList.addEventListener('dragstart', (e) => {
      if (e.target.closest('.project-menu-btn')) {
        e.preventDefault();
        return;
      }
      const item = e.target.closest('.project-item');
      if (!item) return;
      state.draggingProjectSlug = item.dataset.slug;
      state.projectDrop = null;
      item.classList.add('dragging');
      if (e.dataTransfer) {
        e.dataTransfer.effectAllowed = 'move';
        try {
          e.dataTransfer.setData('text/plain', item.dataset.slug);
        } catch (_) {
          // ignore
        }
      }
    });
    projectList.addEventListener('dragover', (e) => {
      if (!state.draggingProjectSlug) return;
      const item = e.target.closest('.project-item');
      if (!item || item.dataset.slug === state.draggingProjectSlug) return;
      e.preventDefault();
      if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
      const rect = item.getBoundingClientRect();
      const after = e.clientY > rect.top + rect.height / 2;
      state.projectDrop = { slug: item.dataset.slug, after };
      for (const other of projectList.querySelectorAll('.project-item')) {
        other.classList.remove('drop-before', 'drop-after');
      }
      item.classList.add(after ? 'drop-after' : 'drop-before');
    });
    projectList.addEventListener('drop', (e) => {
      if (!state.draggingProjectSlug) return;
      e.preventDefault();
      const dragged = state.draggingProjectSlug;
      const drop = state.projectDrop;
      state.draggingProjectSlug = null;
      state.projectDrop = null;
      clearProjectDragClasses();
      if (drop && drop.slug && drop.slug !== dragged) {
        reorderProjects(dragged, drop.slug, drop.after);
      }
    });
    projectList.addEventListener('dragend', () => {
      state.draggingProjectSlug = null;
      state.projectDrop = null;
      clearProjectDragClasses();
    });
  }

  const projectMenu = $('project-menu');
  if (projectMenu) {
    projectMenu.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-project-action]');
      if (!btn) return;
      const slug = btn.dataset.slug;
      const action = btn.dataset.projectAction;
      hideProjectMenu();
      archiveOrRestoreProject(slug, action);
    });
  }

  const sidebarHome = $('sidebar-home');
  if (sidebarHome) sidebarHome.addEventListener('click', () => {
    openHome();
  });
  const sidebarSettings = $('sidebar-settings');
  if (sidebarSettings) sidebarSettings.addEventListener('click', () => {
    openSettingsSection('', 'sidebar-settings');
    closeSidebar();
  });
  const sidebarWhatsNew = $('sidebar-whats-new');
  if (sidebarWhatsNew) sidebarWhatsNew.addEventListener('click', () => {
    openSettingsSection('whats-new', 'sidebar-whats-new');
    closeSidebar();
  });
  const sidebarAbout = $('sidebar-about');
  if (sidebarAbout) sidebarAbout.addEventListener('click', () => {
    openSettingsSection('about', 'sidebar-about');
    closeSidebar();
  });

  const viewBoardBtn = $('view-board-btn');
  if (viewBoardBtn) {
    viewBoardBtn.addEventListener('click', async () => {
      const fromOverview = state.view === 'overview';
      setView('board');
      if (fromOverview) await loadBoard();
    });
  }
  const viewListBtn = $('view-list-btn');
  if (viewListBtn) {
    viewListBtn.addEventListener('click', async () => {
      const fromOverview = state.view === 'overview';
      setView('list');
      if (fromOverview) await loadBoard();
    });
  }
  const viewOverviewBtn = $('view-overview-btn');
  if (viewOverviewBtn) {
    viewOverviewBtn.addEventListener('click', async () => {
      setView('overview');
      await loadOverview();
    });
  }

  const filterInput = $('filter-input');
  let filterTimer = null;
  if (filterInput) {
    filterInput.addEventListener('input', (e) => {
      state.filterQuery = e.target.value;
      clearTimeout(filterTimer);
      filterTimer = setTimeout(() => {
        if (state.view === 'home') loadHome();
        else if (state.view === 'overview') loadOverview();
        else loadBoard();
      }, 220);
    });
    filterInput.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        e.target.blur();
      }
    });
  }

  const humanOnlyToggle = $('human-only-toggle');
  if (humanOnlyToggle) {
    humanOnlyToggle.addEventListener('change', (e) => {
      state.humanOnly = !!e.target.checked;
      if (state.view === 'home') renderHome();
      else if (state.view === 'overview') renderOverview();
      else {
        renderBoard();
        renderList();
      }
    });
  }

  const archivedOnlyToggle = $('archived-only-toggle');
  if (archivedOnlyToggle) {
    archivedOnlyToggle.addEventListener('change', async (e) => {
      state.archivedOnly = !!e.target.checked;
      if (state.view === 'home' || state.view === 'overview') return;
      await loadBoard();
    });
  }

  const searchOpenBtn = $('search-open-btn');
  if (searchOpenBtn) searchOpenBtn.addEventListener('click', openSearch);
  const newTaskBtn = $('new-task-btn');
  if (newTaskBtn) newTaskBtn.addEventListener('click', () => openQuickAdd('todo'));

  const bulkBar = $('bulk-bar');
  if (bulkBar) {
    bulkBar.addEventListener('click', (e) => {
      if (e.target.closest('#bulk-move-btn')) {
        const select = $('bulk-move-status');
        if (select) bulkMoveSelected(select.value);
        return;
      }
      if (e.target.closest('#bulk-tag-btn')) {
        const input = $('bulk-tag-input');
        if (input) bulkTagSelected(input.value).then(() => { input.value = ''; });
        return;
      }
      if (e.target.closest('#bulk-delete-btn')) {
        bulkDeleteSelected();
        return;
      }
      if (e.target.closest('#bulk-clear-btn')) {
        state.selectedIds.clear();
        state.selectionAnchor = null;
        updateSelectionClasses();
        renderBulkBar();
      }
    });
    bulkBar.addEventListener('keydown', (e) => {
      if (e.target.id === 'bulk-tag-input' && e.key === 'Enter') {
        e.preventDefault();
        const input = $('bulk-tag-input');
        if (input) bulkTagSelected(input.value).then(() => { input.value = ''; });
      }
    });
  }

  const boardEl = $('board');
  if (boardEl) {
    boardEl.addEventListener('click', (e) => {
      if (e.target.closest('#empty-new-project-btn')) {
        openNewProjectForm();
        return;
      }
      const addBtn = e.target.closest('.column-add');
      if (addBtn) {
        openQuickAdd(addBtn.dataset.status);
        return;
      }
      if (e.target.closest('.quick-add-cancel')) {
        state.quickAdd = null;
        state.focusQuickAdd = false;
        renderBoard();
        return;
      }
      const card = e.target.closest('.task-card');
      if (!card) return;
      const taskId = Number(card.dataset.taskId);
      if (e.metaKey || e.ctrlKey) {
        toggleSelection(taskId, true);
      } else if (e.shiftKey) {
        rangeSelect(taskId);
      } else {
        state.selectionAnchor = taskId;
        openTaskPanel(card.dataset.taskRef);
      }
    });
    boardEl.addEventListener('submit', async (e) => {
      const form = e.target.closest('.quick-add');
      if (!form) return;
      e.preventDefault();
      const status = form.dataset.status;
      const input = form.querySelector('.quick-add-input');
      const title = input ? input.value.trim() : '';
      if (!title) {
        if (input) input.focus();
        return;
      }
      const project = activeProjectObj();
      if (!project) {
        showToast(t('errorNoProject'), 'error');
        return;
      }
      try {
        await api('/api/tasks', {
          method: 'POST',
          body: { project: project.slug, title, status },
        });
        state.quickAdd = null;
        state.focusQuickAdd = false;
        await loadBoard();
      } catch (err) {
        showToast(err.message, 'error');
      }
    });
    boardEl.addEventListener('input', (e) => {
      if (e.target.classList && e.target.classList.contains('quick-add-input') && state.quickAdd) {
        state.quickAdd.title = e.target.value;
      }
    });
    boardEl.addEventListener('dragstart', onBoardDragStart);
    boardEl.addEventListener('dragend', onBoardDragEnd);
    boardEl.addEventListener('dragover', onBoardDragOver);
    boardEl.addEventListener('drop', onBoardDrop);
    boardEl.addEventListener('mousedown', onBoardMouseDown);
  }

  for (const id of ['home-view', 'overview-view']) {
    const viewEl = $(id);
    if (!viewEl) continue;
    viewEl.addEventListener('click', (e) => {
      const row = e.target.closest('.home-task');
      if (row) openTaskPanel(row.dataset.taskRef);
    });
  }

  const listEl = $('list-view');
  if (listEl) {
    listEl.addEventListener('click', (e) => {
      const sortBtn = e.target.closest('[data-sort-key]');
      if (sortBtn) {
        const key = sortBtn.dataset.sortKey;
        if (state.listSort.key === key) state.listSort.dir *= -1;
        else state.listSort = { key, dir: 1 };
        renderList();
        return;
      }
      const row = e.target.closest('.list-row[data-task-ref]');
      if (row) openTaskPanel(row.dataset.taskRef);
    });
    listEl.addEventListener('change', (e) => {
      if (e.target.id === 'list-group') {
        state.listGroup = e.target.value;
        renderList();
      }
    });
  }

  const settingsEl = $('settings-view');
  if (settingsEl) {
    settingsEl.addEventListener('change', async (e) => {
      const toggle = e.target.closest('[data-setting-toggle]');
      if (toggle) {
        const key = toggle.dataset.settingToggle;
        await patchSettings({ [key]: !!toggle.checked });
        return;
      }
      if (e.target.matches('[data-hidden-prop]')) {
        await enqueueHiddenPropertyChange(e.target.dataset.hiddenProp, !!e.target.checked);
        return;
      }
      if (e.target.id === 'settings-theme') {
        await patchSettings({ theme: e.target.value });
        return;
      }
      if (e.target.id === 'settings-language') {
        await patchSettings({ language: e.target.value });
      }
    });
    settingsEl.addEventListener('click', async (e) => {
      if (e.target.closest('#settings-back-btn')) {
        await returnFromSettings();
        return;
      }
      if (e.target.closest('#settings-retention-save')) {
        const input = $('settings-retention');
        const raw = input ? input.value.trim() : '';
        const n = Number(raw);
        if (!raw || !Number.isInteger(n) || n < 1) {
          showToast(t('invalidRetention'), 'error');
          if (input) input.focus();
          return;
        }
        await patchSettings({ events_retention: n });
      }
    });
    settingsEl.addEventListener('keydown', (e) => {
      if (e.target.id === 'settings-retention' && e.key === 'Enter') {
        e.preventDefault();
        const btn = $('settings-retention-save');
        if (btn) btn.click();
      }
    });
  }

  const panelEl = $('task-panel');
  if (panelEl) {
    const panelClose = $('panel-close');
    if (panelClose) panelClose.addEventListener('click', handlePanelEscape);
    const panelExpand = $('panel-expand');
    if (panelExpand) {
      panelExpand.addEventListener('click', () => {
        state.panel.expanded = !state.panel.expanded;
        panelEl.classList.toggle('expanded', state.panel.expanded);
      });
    }
    panelEl.addEventListener('paste', (e) => {
      if (!state.panel.open || isHidden('images')) return;
      const files = extractFiles(e.clipboardData);
      if (files.length) {
        e.preventDefault();
        for (const file of files) uploadImageFile(file);
      }
    });
    panelEl.addEventListener('dragover', (e) => {
      if (!state.panel.open || isHidden('images')) return;
      const types = e.dataTransfer && e.dataTransfer.types ? Array.from(e.dataTransfer.types) : [];
      if (types.includes('Files')) {
        e.preventDefault();
        if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
      }
    });
    panelEl.addEventListener('drop', (e) => {
      if (!state.panel.open || isHidden('images')) return;
      const files = e.dataTransfer ? Array.from(e.dataTransfer.files || []) : [];
      if (files.length) {
        e.preventDefault();
        for (const file of files) uploadImageFile(file);
      }
    });
  }

  const panelBody = $('panel-body');
  if (panelBody) {
    panelBody.addEventListener('click', (e) => {
      const removeTagBtn = e.target.closest('[data-remove-tag]');
      if (removeTagBtn) {
        const idx = Number(removeTagBtn.dataset.removeTag);
        if (idx >= 0 && idx < state.panel.tags.length) {
          state.panel.tags.splice(idx, 1);
          markPanelDirty();
          renderTagsEditor(true);
        }
        return;
      }
      const removeWaitBtn = e.target.closest('[data-remove-wait]');
      if (removeWaitBtn) {
        const idx = Number(removeWaitBtn.dataset.removeWait);
        if (idx >= 0 && idx < state.panel.waits.length) {
          state.panel.waits.splice(idx, 1);
          markPanelDirty();
          renderWaitsEditor();
          const input = $('waits-search');
          if (input) input.focus();
        }
        return;
      }
      const waitResult = e.target.closest('[data-wait-ref]');
      if (waitResult) {
        addWaitRef(waitResult.dataset.waitRef);
        return;
      }
      if (e.target.closest('#comment-add-btn')) {
        addCommentFromPanel();
        return;
      }
      if (e.target.closest('#image-pick-btn')) {
        const fileInput = $('image-file-input');
        if (fileInput) fileInput.click();
        return;
      }
      if (e.target.closest('#panel-move-btn')) {
        movePanelTask();
        return;
      }
      if (e.target.closest('#panel-delete-btn')) {
        deletePanelTask();
        return;
      }
      if (e.target.closest('#panel-archive-btn')) {
        togglePanelArchive();
        return;
      }
      if (e.target.closest('#panel-release-btn')) {
        releasePanelClaim();
        return;
      }
      if (e.target.closest('#panel-close-btn')) {
        handlePanelEscape();
      }
    });
    panelBody.addEventListener('keydown', (e) => {
      if (e.target.id === 'tag-input' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        if (e.key === 'Enter' || e.key === ',') {
          e.preventDefault();
          e.stopPropagation();
          commitTagInput(true);
          return;
        }
        if (e.key === 'Backspace' && e.target.value === '' && state.panel.tags.length) {
          e.preventDefault();
          state.panel.tags.pop();
          markPanelDirty();
          renderTagsEditor(true);
          return;
        }
      }
      if (e.target.id === 'waits-search' && e.key === 'Enter' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        e.preventDefault();
        e.stopPropagation();
        addWaitFromSearch();
      }
    });
    panelBody.addEventListener('input', (e) => {
      if (e.target.id === 'panel-description') {
        const preview = $('description-preview');
        if (preview) preview.innerHTML = renderMarkdown(e.target.value, { imagesVisible: !isHidden('images') });
        markPanelDirty();
        renderImagePreviews();
      } else if (e.target.id === 'panel-url') {
        const preview = $('panel-url-preview');
        if (preview) preview.innerHTML = urlPreviewHTML(e.target.value);
        markPanelDirty();
      } else if (e.target.id === 'waits-search') {
        state.panel.waitSearch = e.target.value;
        renderWaitsResults();
      } else if (e.target.id === 'comment-input') {
        // Comment drafts are transient and not part of the panel field dirty state.
      } else if (e.target.closest && e.target.closest('#panel-form')) {
        markPanelDirty();
      }
    });
    panelBody.addEventListener('change', (e) => {
      if (e.target.id === 'image-file-input') {
        const file = e.target.files && e.target.files[0];
        if (file) uploadImageFile(file);
        e.target.value = '';
        return;
      }
      if (e.target.id === 'comment-input') return;
      if (e.target.closest && e.target.closest('#panel-form')) markPanelDirty();
    });
    panelBody.addEventListener('focusout', (e) => {
      if (e.target.id === 'tag-input') commitTagInput(false);
    });
    panelBody.addEventListener('submit', (e) => {
      if (e.target.id === 'panel-form') {
        e.preventDefault();
        saveAndClosePanel();
      }
    });
  }

  const searchOverlay = $('search-overlay');
  if (searchOverlay) {
    searchOverlay.addEventListener('click', (e) => {
      if (e.target === searchOverlay) closeSearch();
    });
  }
  const searchClose = $('search-close');
  if (searchClose) searchClose.addEventListener('click', closeSearch);
  const searchInput = $('search-input');
  if (searchInput) {
    searchInput.addEventListener('input', (e) => {
      state.search.query = e.target.value;
      state.search.results = [];
      clearTimeout(state.search.timer);
      if (!state.search.query.trim()) {
        renderSearchResults();
        return;
      }
      state.search.timer = setTimeout(() => { runSearch(); }, 180);
    });
    searchInput.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') {
        e.preventDefault();
        if (state.search.results.length) {
          openSearchResult(state.search.selected || 0);
        } else if (state.search.query.trim()) {
          runSearch();
        }
        return;
      }
      if (e.key === 'ArrowDown') {
        if (!state.search.results.length) return;
        e.preventDefault();
        state.search.selected = Math.min(state.search.results.length - 1, state.search.selected + 1);
        renderSearchResults();
        const selected = document.querySelector('#search-results .search-result.selected');
        if (selected && selected.scrollIntoView) selected.scrollIntoView({ block: 'nearest' });
        return;
      }
      if (e.key === 'ArrowUp') {
        if (!state.search.results.length) return;
        e.preventDefault();
        state.search.selected = Math.max(0, state.search.selected - 1);
        renderSearchResults();
        const selected = document.querySelector('#search-results .search-result.selected');
        if (selected && selected.scrollIntoView) selected.scrollIntoView({ block: 'nearest' });
      }
    });
  }
  const searchResults = $('search-results');
  if (searchResults) {
    searchResults.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-search-index]');
      if (!btn) return;
      openSearchResult(Number(btn.dataset.searchIndex));
    });
  }

  document.addEventListener('click', (e) => {
    if (state.projectMenuOpen && !e.target.closest('#project-menu') && !e.target.closest('.project-menu-btn')) {
      hideProjectMenu();
    }
  });

  document.addEventListener('keydown', (e) => {
    const panelOpen = state.panel.open;
    if (panelOpen) {
      if ((e.metaKey || e.ctrlKey) && e.key === 'Enter') {
        e.preventDefault();
        saveAndClosePanel();
        return;
      }
      if (e.key === 'Tab' && !e.shiftKey && !e.metaKey && !e.ctrlKey && !e.altKey) {
        const desc = $('panel-description');
        if (desc && document.activeElement !== desc) {
          e.preventDefault();
          desc.focus();
          return;
        }
      }
    }
    if (e.key === 'Escape') {
      if (state.search.open) {
        e.preventDefault();
        closeSearch();
        return;
      }
      if (state.projectMenuOpen) {
        hideProjectMenu();
        return;
      }
      const app = $('app');
      if (app && app.classList.contains('sidebar-open')) {
        closeSidebar();
        return;
      }
      if (state.panel.open) {
        e.preventDefault();
        handlePanelEscape();
        return;
      }
      if (state.quickAdd) {
        state.quickAdd = null;
        state.focusQuickAdd = false;
        renderBoard();
        return;
      }
      const active = document.activeElement;
      if (active && active.id === 'filter-input') {
        active.blur();
        return;
      }
      if (state.selectedIds.size) {
        state.selectedIds.clear();
        state.selectionAnchor = null;
        updateSelectionClasses();
        renderBulkBar();
        return;
      }
      return;
    }
    if (state.search.open) return;
    if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      openSearch();
      return;
    }
    const active = document.activeElement;
    const activeTag = active ? active.tagName : '';
    const activeType = active && activeTag === 'INPUT' ? String(active.type || 'text').toLowerCase() : '';
    const isTyping = active && (
      active.isContentEditable ||
      activeTag === 'TEXTAREA' ||
      activeTag === 'SELECT' ||
      (activeTag === 'INPUT' && !['checkbox', 'radio', 'button', 'submit', 'reset', 'file', 'range', 'color'].includes(activeType))
    );
    if (isTyping) return;
    if (panelOpen) return;
    if (e.metaKey || e.ctrlKey || e.altKey) return;
    if (e.key === 'f') {
      e.preventDefault();
      const input = $('filter-input');
      if (input) {
        input.focus();
        input.select();
      }
      return;
    }
    if (e.key === 'n') {
      e.preventDefault();
      openQuickAdd('todo');
      return;
    }
    if (e.key === '/') {
      e.preventDefault();
      openSearch();
    }
  });
}

/* ---- Panel resize ---- */

function initPanelResize() {
  const panel = $('task-panel');
  const handle = $('panel-resize');
  if (!panel || !handle) return;
  try {
    const saved = Number(localStorage.getItem('tsugi.panelWidth'));
    if (Number.isFinite(saved) && saved >= 320) panel.style.width = Math.max(320, Math.min(window.innerWidth, saved)) + 'px';
  } catch (_) {
    // ignore
  }
  let dragging = false;
  const onMove = (e) => {
    if (!dragging) return;
    const width = Math.max(320, Math.min(window.innerWidth, window.innerWidth - e.clientX));
    panel.classList.remove('expanded');
    state.panel.expanded = false;
    panel.style.width = Math.round(width) + 'px';
  };
  const onUp = () => {
    if (!dragging) return;
    dragging = false;
    document.removeEventListener('mousemove', onMove);
    document.removeEventListener('mouseup', onUp);
    document.body.style.userSelect = '';
    try {
      localStorage.setItem('tsugi.panelWidth', String(Math.round(panel.getBoundingClientRect().width)));
    } catch (_) {
      // ignore
    }
  };
  handle.addEventListener('mousedown', (e) => {
    if (e.button !== 0) return;
    e.preventDefault();
    dragging = true;
    document.body.style.userSelect = 'none';
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  });
  handle.addEventListener('dblclick', () => {
    panel.style.width = '';
    panel.classList.remove('expanded');
    state.panel.expanded = false;
    try {
      localStorage.removeItem('tsugi.panelWidth');
    } catch (_) {
      // ignore
    }
  });
}

/* ---- Boot ---- */

async function init() {
  bindEvents();
  initPanelResize();
  applyTheme();
  applyI18n();
  renderBulkBar();

  try {
    const cursorData = await api('/api/events?wait=0');
    if (cursorData && typeof cursorData.last === 'string') state.eventCursor = cursorData.last;
  } catch (_) {
    // Polling without a cursor still works; it starts at the current head.
  }

  try {
    const results = await Promise.all([api('/api/settings'), api('/api/projects')]);
    state.settings = normalizeSettings(results[0]);
    state.projects = Array.isArray(results[1].projects) ? results[1].projects : [];
    let savedActive = null;
    try {
      savedActive = localStorage.getItem('tsugi.activeProject');
    } catch (_) {
      savedActive = null;
    }
    const savedValid = !!(savedActive && state.projects.some((p) => p.slug === savedActive));
    if (savedValid) {
      state.activeProject = savedActive;
      state.view = 'board';
    } else {
      state.activeProject = null;
      state.view = 'home';
    }
    applyTheme();
    applyI18n();
    renderSidebar();
    renderTopbar();
    renderSettings();
    if (savedValid) {
      setView('board');
      await loadBoard();
    } else {
      setView('home');
      await loadHome();
    }
  } catch (err) {
    showToast(err.message, 'error');
  }

  setInterval(updateRelativeTimes, 30000);
  pollEvents();
}

if (typeof document !== 'undefined') {
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', init);
  } else {
    init();
  }
  window.addEventListener('beforeunload', () => {
    state.pollingStopped = true;
    if (state.pollAbort) {
      try {
        state.pollAbort.abort();
      } catch (_) {
        // ignore
      }
    }
  });
}
