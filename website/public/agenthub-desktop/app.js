/* AgentHub Desktop demo: shell navigation + isolated views. */
document.addEventListener('DOMContentLoaded', () => {
  const locale = new URLSearchParams(window.location.search).get('lang') === 'en' ? 'en' : 'zh';
  const DEMO_PREVIEW_URL = locale === 'en' ? './preview-en.html' : './preview.html';
  document.documentElement.lang = locale === 'en' ? 'en' : 'zh-CN';

  const enText = {
    '最小化': 'Minimize',
    '最大化': 'Maximize',
    '关闭': 'Close',
    '查看 Demo User 资料': 'View Demo User profile',
    '对话': 'Chats',
    '打开对话': 'Open chats',
    '联系人': 'Contacts',
    '打开联系人': 'Open contacts',
    '云文档': 'Cloud Docs',
    '打开云文档': 'Open cloud docs',
    '任务': 'Tasks',
    '打开任务': 'Open tasks',
    '项目': 'Projects',
    '打开项目': 'Open projects',
    '设置': 'Settings',
    '应用设置': 'App settings',
    '切换深色': 'Switch to dark',
    '切换浅色': 'Switch to light',
    '搜索...': 'Search...',
    '正在整理 B0 SQLite 迁移方案': 'Preparing the B0 SQLite migration plan',
    'Agent 协作群': 'Agent collaboration',
    'Orchestrator 已汇总各 Agent 进度': 'Orchestrator summarized agent progress',
    '静态预览已就绪，可打开检查': 'Static preview is ready to inspect',
    '4 个子任务已分派，等待 Builder...': '4 subtasks assigned, waiting for Builder...',
    '代码审查已通过，0 个阻塞项': 'Code review passed, 0 blockers',
    '我看下项目页和私聊入口': 'I will check project pages and direct messages',
    '云文档列表可以再收紧一点': 'The cloud doc list can be tighter',
    'AI 游戏项目': 'AI game project',
    '深度研究团队 · 5 人': 'Deep research team · 5 people',
    '文档重构': 'Docs refactor',
    '已完成': 'Completed',
    '完成': 'Done',
    '前端实现': 'Frontend implementation',
    '消息': 'Messages',
    '新建频道': 'New channel',
    '搜索': 'Search',
    '新任务': 'New task',
    '确认项': 'Approvals',
    '会话设置': 'Session settings',
    '收起概览': 'Collapse overview',
    '展开概览': 'Expand overview',
    '正在载入 Builder 会话...': 'Loading Builder session...',
    '发消息给 AgentHub': 'Message AgentHub',
    '调整右侧栏宽度': 'Resize right panel',
    '右侧工作区': 'Right workspace',
    '概览': 'Overview',
    '浏览器': 'Browser',
    '文件': 'Files',
    '新建右侧窗口': 'New right-side window',
    '内置浏览器预览': 'Embedded browser preview',
    '后退': 'Back',
    '前进': 'Forward',
    '刷新': 'Refresh',
    '关闭预览': 'Close preview',
    'AgentHub Desktop 预览': 'AgentHub Desktop preview',
    '只读预览': 'Read only preview',
    '待办': 'Todo',
    '折叠 待办': 'Collapse todo',
    '展开 待办': 'Expand todo',
    'B0 SQLite 迁移': 'B0 SQLite migration',
    '梳理现有会话表与消息索引': 'Review current session tables and message indexes',
    '确认 FTS5 搜索字段边界': 'Confirm FTS5 search-field boundaries',
    '生成迁移顺序与回滚脚本': 'Generate migration order and rollback scripts',
    '补充性能验证清单': 'Add performance verification checklist',
    '产物': 'Artifacts',
    '折叠 产物': 'Collapse artifacts',
    '展开 产物': 'Expand artifacts',
    'Builder 工作目录': 'Builder workspace',
    '最终文件': 'Final file',
    '工作文件': 'Working files',
    '2026年6月6日 · 14:42': 'June 6, 2026 · 14:42',
    '帮我给 AgentHub Desktop 做 B0 SQLite 迁移方案。要先看现有消息模型和索引路径，输出迁移 SQL、回滚点和需要验证的 UI 历史消息块。': 'Help me design a B0 SQLite migration plan for AgentHub Desktop. First inspect the current message model and index paths, then output migration SQL, rollback points, and UI history blocks that need verification.',
    '运行中': 'Running',
    '收到，我会先做运行隔离和代码定位': 'Got it. I will isolate the run and locate the code first.',
    '这次任务会按真实执行流推进：建立 worktree、加载调试和验证 skill、读取消息块类型、搜索 SQLite/FTS 入口，再生成迁移草案。': 'I will follow the real execution flow: create a worktree, load debugging and verification skills, read message block types, search SQLite/FTS entry points, then draft the migration.',
    '初始化会话': 'Initialize session',
    '模型、工具权限和当前项目上下文已加载': 'Model, tool permissions, and project context loaded',
    '创建隔离 worktree': 'Create isolated worktree',
    '加载 skill': 'Load skills',
    '进入代码定位阶段': 'Enter code-location phase',
    '读取消息模型和 SQLite 索引入口': 'Read the message model and SQLite index entry points',
    '正在分析当前 Desktop 消息模型、Edge Server 会话表和本地缓存边界。需要避免把搜索索引和用户草稿放进同一事务。': 'Analyzing the Desktop message model, Edge Server session tables, and local cache boundaries. Search indexes and user drafts should not share the same transaction.',
    '已运行 3 条命令': 'Ran 3 commands',
    '读取消息模型、搜索结构化块、定位 SQLite/FTS 入口': 'Read message models, searched structured blocks, and located SQLite/FTS entry points',
    '定位完成': 'Located',
    '找到迁移边界': 'Migration boundary found',
    '消息正文、工具调用、文件变更、审批、上下文使用和子 Agent 事件需要保留 block kind。搜索只走 text/code/status/citation 的摘要字段，其他结构保持 JSON。': 'Message text, tool calls, file changes, approvals, context usage, and child-agent events must preserve block kind. Search should index only summaries for text/code/status/citation while other structures remain JSON.',
    'Reviewer 复核 schema 风险': 'Reviewer checks schema risk',
    '写入中': 'Writing',
    '生成迁移草案': 'Draft migration',
    '已批准': 'Approved',
    '已拒绝': 'Rejected',
    '刚刚': 'Now',
    '分区': 'Section',
    '折叠': 'Collapse',
    '展开': 'Expand',
    '已复制': 'Copied',
    '新频道会在真实桌面端创建': 'New channels will be created in the real desktop app',
    '前端重构任务已置顶，Builder 正在整理 B0 SQLite 迁移方案，Reviewer 和 Deployer 后续跟进验收。': 'Frontend refactor is pinned. Builder is preparing the B0 SQLite migration plan, and Reviewer and Deployer will follow with validation.',
    '由 Demo User 置顶': 'Pinned by Demo User',
    'B0 SQLite 迁移任务': 'B0 SQLite migration task',
    '运行时间线': 'Run timeline',
    '深度思考': 'Deep thinking',
    '正在分析 schema 边界和回滚风险': 'Analyzing schema boundaries and rollback risk',
    '当前推理': 'Current reasoning',
    '思考完成': 'Thinking complete',
    '推理内容已折叠': 'Reasoning is collapsed',
    '推理摘要': 'Reasoning summary',
    '读取 MessageBlock 联合类型和 ToolResultBlock 子类型。': 'Read MessageBlock union types and ToolResultBlock subtypes.',
    '确认 Desktop 历史消息里会出现的结构化块类型。': 'Confirm structured block types that appear in Desktop history.',
    '定位 Hub/Edge/Desktop 侧的消息持久化和搜索入口。': 'Locate message persistence and search entry points across Hub, Edge, and Desktop.',
    '检查历史消息、附件索引、搜索回放和审批记录是否会被迁移破坏。': 'Check whether migration breaks history, attachment indexes, search replay, or approval records.',
    'Builder 继续产出迁移 SQL；Reviewer 并行复核风险；Browser QA 等待 UI 历史消息块验证。': 'Builder continues producing migration SQL. Reviewer checks risks in parallel. Browser QA waits to validate UI history blocks.',
    '上下文使用': 'Context usage',
    '写入中': 'Writing',
    '我会新增线程表、消息块表和 FTS shadow index。回滚点放在切换查询路径之前，避免旧历史消息不可读。': 'I will add thread tables, message block tables, and an FTS shadow index. The rollback point stays before switching query paths so old history remains readable.',
    '已编辑 2 个文件': 'Edited 2 files',
    '生成迁移 SQL，并把线程导航切到新的 updated_at 顺序': 'Generate migration SQL and switch thread navigation to the new updated_at order',
    '部署/写入审批': 'Deploy/write approval',
    '生成迁移 SQL 和导航 hook 更新，需要写入工作区文件。': 'Generate migration SQL and navigation hook updates that need workspace writes.',
    '批准': 'Approve',
    '拒绝': 'Reject',
    'ChatView snapshot、timeline 展开态、回滚说明均通过': 'ChatView snapshot, expanded timeline state, and rollback notes all passed',
    '已验证历史消息渲染': 'Verified history message rendering',
    '验证历史消息块、timeline snapshot 和回滚说明渲染。': 'Verify history message blocks, timeline snapshot, and rollback note rendering.',
    'Browser QA 截图验证': 'Browser QA screenshot validation',
    'Desktop 历史消息中 thinking、tool、subagent、diff、approval 块均可见，左边缘已按消息列对齐。': 'Thinking, tool, subagent, diff, and approval blocks are visible in Desktop history, aligned to the message column.',
    '迁移方案已完成': 'Migration plan complete',
    '产物包括迁移 SQL、线程导航 hook 调整、回滚说明和验证清单。下一步交给 Reviewer 做风险复核，确认后再由 Deployer 做预览发布。': 'Artifacts include migration SQL, thread navigation hook changes, rollback notes, and a validation checklist. Reviewer checks risk next, then Deployer prepares preview release.',
    '运行结果': 'Run result',
    '运行失败': 'Run failed',
    '输入 38.4k · 输出 6.2k · 工具 7 次 · 子 Agent 2 个 · 耗时 8m12s': 'Input 38.4k · output 6.2k · 7 tool calls · 2 child agents · 8m12s',
    '部署/写入审批 ': 'Deploy/write approval ',
    '迁移 SQL、线程导航 hook、回滚说明': 'Migration SQL, thread navigation hook, rollback notes',
    'Builder 产出 3 项变更': 'Builder produced 3 changes',
    '迁移草案已写好': 'Migration draft is ready',
    '我保留了 thread、message block、tool event 三层结构。FTS 只索引可搜索摘要，审批和上下文使用保留 JSON block，避免回放丢状态。': 'I kept the thread, message block, and tool event layers. FTS indexes searchable summaries only, while approvals and context usage stay as JSON blocks to preserve replay state.',
    '复核中': 'Reviewing',
    '我先看两个风险点': 'I will check two risk points first',
    '第一是 FTS shadow table 是否会误收草稿；第二是历史消息 block 的 kind 在迁移后是否还能被 Desktop 正确渲染。': 'First, whether the FTS shadow table accidentally indexes drafts; second, whether migrated history block kinds still render correctly in Desktop.',
    'Reviewer 已检查 2 个风险': 'Reviewer checked 2 risks',
    'FTS 字段边界通过，审批记录需要补一条验证用例': 'FTS field boundaries passed; approval records need one more validation case',
    '确认 FTS5 只索引 thread_id、author、body 摘要字段。': 'Confirm FTS5 indexes only thread_id, author, and body summary fields.',
    '确认结构化 block 在迁移后仍保留 kind 和 payload。': 'Confirm structured blocks still keep kind and payload after migration.',
    '补充审批回放验证': 'Add approval replay validation',
    '检查 approval block 在历史消息中是否可恢复按钮状态。': 'Check whether approval blocks can restore button state in history.',
    '待命': 'Standing by',
    '预览检查清单已准备': 'Preview checklist is ready',
    '我不会提前发布，只准备本地预览检查：历史消息回放、折叠步骤、云文档嵌入页、项目页入口和右侧概览。': 'I will not publish early. I will prepare local preview checks for history replay, collapsed steps, cloud docs embed, project entry, and right overview.',
    'Deployer 准备 4 项验收': 'Deployer prepared 4 validation items',
    '本地预览、截图检查、交互验证、产物列表': 'Local preview, screenshot review, interaction check, artifact list',
    '确认 demo 预览服务可访问。': 'Confirm the demo preview service is reachable.',
    '截图验证协作群、Builder 私聊和右侧概览。': 'Screenshot-check collaboration group, Builder DM, and right overview.',
    '汇总': 'Summary',
    '当前协作状态': 'Current collaboration status',
    'Builder 已交付迁移草案；Reviewer 正在补审批回放验证；Deployer 已准备预览清单但未发布。下一步等 Reviewer 结论后进入预览验收。': 'Builder delivered the migration draft. Reviewer is adding approval replay validation. Deployer has a preview checklist ready but has not published. Next, wait for Reviewer results before preview validation.',
    '协作运行 / DeepSeek-V4-Pro': 'Collaboration run / DeepSeek-V4-Pro',
    '协作进度 78% · Builder 完成 · Reviewer 复核中 · Deployer 待命 · 待办 1 项': 'Collaboration progress 78% · Builder done · Reviewer reviewing · Deployer standing by · 1 todo'
  };

  function t(text) {
    if (locale !== 'en') return text;
    return enText[text] || text;
  }

  function localizeString(value) {
    if (locale !== 'en' || !value) return value;
    return enText[value] || value;
  }

  function applyLocale(root = document) {
    if (locale !== 'en') return;
    const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
    const textNodes = [];
    while (walker.nextNode()) textNodes.push(walker.currentNode);
    textNodes.forEach(node => {
      const raw = node.nodeValue || '';
      const leading = raw.match(/^\s*/)?.[0] || '';
      const trailing = raw.match(/\s*$/)?.[0] || '';
      const key = raw.trim();
      if (enText[key]) node.nodeValue = `${leading}${enText[key]}${trailing}`;
    });
    root.querySelectorAll?.('[title], [aria-label], [placeholder]').forEach(el => {
      ['title', 'aria-label', 'placeholder'].forEach(attr => {
        const value = el.getAttribute(attr);
        const next = localizeString(value);
        if (next !== value) el.setAttribute(attr, next);
      });
    });
  }

  const main = document.querySelector('.main');
  const app = document.querySelector('.app');
  const inspector = document.querySelector('.inspector');
  const inspectorResizer = document.querySelector('.inspector-resizer');
  const initialChatShell = main.innerHTML;
  const inspectorWidth = {
    min: 300,
    max: 760,
    collapse: 220,
    restore: 260,
    value: 400,
    pending: 400,
    raf: 0,
    resizing: false,
    input: ''
  };

  let transcript;
  let pinSlot;
  let composerInput;
  let sendBtn;
  let currentChatId = 'builder';
  let currentChatPane = 'messages';
  let currentAgentPane = 'installed';
  let currentRunPane = 'owned';
  let inspectorPreviewFile = null;
  const dismissedPins = new Set();
  let currentAgentId = 'builder-agent';
  let selectableSerial = 0;

  function setDemoTheme(theme) {
    const next = theme === 'dark' ? 'dark' : 'light';
    const railTheme = document.querySelector('.rail-theme');
    document.documentElement.setAttribute('data-theme', next);
    if (railTheme) {
      railTheme.title = t(next === 'dark' ? '切换浅色' : '切换深色');
      railTheme.setAttribute('aria-label', railTheme.title);
    }
  }

  window.addEventListener('message', event => {
    if (event.data?.type !== 'agenthub-home-theme') return;
    setDemoTheme(event.data.theme);
  });

  const selectableSelectors = [
    '.msg-bubble',
    '.user-msg-row',
    '.tool-card',
    '.diff-card',
    '.approval-card',
    '.deploy-card',
    '.embedded-row',
    '.project-run',
    '.project-artifact',
    '.doc-row',
    '.agent-config-row',
    '.market-card',
    '.market-list-row',
    '.service-card',
    '.project-announcement',
    '.member-row',
    '.state-panel',
    '.run-session-card',
    '.agent-detail-block',
    '.file-change-card',
    '.agent-approval-card'
  ];
  const selectionState = {
    active: false,
    selectedIds: new Set(),
    anchorId: '',
    contextId: '',
    pressTimer: null,
    pressCard: null,
    pressX: 0,
    pressY: 0,
    dragActive: false,
    dragStartX: 0,
    dragStartY: 0,
    dragBaseIds: new Set(),
    dragAdditive: false,
    dragMoved: false,
    suppressNextClick: false
  };

  function selectableQuery() {
    return selectableSelectors.join(',');
  }

  function clampInspectorWidth(value) {
    return Math.min(inspectorWidth.max, Math.max(inspectorWidth.min, Math.round(value)));
  }

  function setInspectorWidth(value) {
    inspectorWidth.value = clampInspectorWidth(value);
    app.style.setProperty('--inspector-w', `${inspectorWidth.value}px`);
    inspectorResizer?.setAttribute('aria-valuenow', String(inspectorWidth.value));
  }

  function setInspectorCollapsed(collapsed) {
    app.classList.toggle('inspector-collapsed', collapsed);
    document.querySelectorAll('.inspector-toggle-btn').forEach(toggle => {
      toggle.title = t(collapsed ? '展开概览' : '收起概览');
      toggle.setAttribute('aria-label', toggle.title);
    });
  }

  setInspectorWidth(inspectorWidth.value);
  if (inspectorResizer) {
    inspectorResizer.setAttribute('aria-valuemin', String(inspectorWidth.min));
    inspectorResizer.setAttribute('aria-valuemax', String(inspectorWidth.max));
  }

  function refreshSelectableCards(root = document) {
    const scope = root instanceof Element || root instanceof Document ? root : document;
    scope.querySelectorAll(selectableQuery()).forEach((card, index) => {
      if (card.closest('.card-context-menu, .multi-select-bar, .profile-popover, .modal-backdrop')) return;
      if (!card.dataset.selectableCard) {
        selectableSerial += 1;
        const kind = card.className?.toString().split(/\s+/).find(name => selectableSelectors.includes(`.${name}`)) || 'card';
        card.dataset.selectableCard = `${kind}-${selectableSerial}`;
      }
      card.dataset.cardIndex = String(index);
      card.setAttribute('aria-selected', selectionState.selectedIds.has(card.dataset.selectableCard) ? 'true' : 'false');
      if (!card.matches('button, a, input, textarea, select') && !card.hasAttribute('tabindex')) {
        card.setAttribute('tabindex', '0');
      }
    });
    if (typeof syncSelectionClasses === 'function') syncSelectionClasses();
  }

  const agentConfigs = [
    {
      id: 'builder-agent',
      name: 'Builder',
      role: '代码实现',
      engine: 'Claude Code',
      model: 'DeepSeek-V4-Pro',
      mode: 'Plan → Code',
      approval: '写文件前确认',
      scope: '当前项目',
      state: 'running',
      skills: ['Read File', 'Write File', 'Shell', 'Git Diff'],
      tools: { 'Read File': '允许', 'Write File': '允许', Shell: '允许', 'Git Diff': '需确认', 'Browser Screenshot': '需确认' }
    },
    {
      id: 'reviewer-agent',
      name: 'Reviewer',
      role: '审查与验收',
      engine: 'Claude Code',
      model: 'DeepSeek-V4-Pro',
      mode: 'Review',
      approval: '只读默认允许',
      scope: '当前项目',
      state: 'ready',
      skills: ['Read File', 'Git Diff', 'Browser Screenshot'],
      tools: { 'Read File': '允许', 'Write File': '禁止', Shell: '需确认', 'Git Diff': '允许', 'Browser Screenshot': '允许' }
    },
    {
      id: 'researcher-agent',
      name: 'Researcher',
      role: '资料研究',
      engine: 'DeepSeek',
      model: 'DeepSeek-V4-Pro',
      mode: 'Research',
      approval: '外部访问前确认',
      scope: '文档库',
      state: 'idle',
      skills: ['Web 摘要', '文档库', '引用整理'],
      tools: { 'Read File': '允许', 'Write File': '需确认', Shell: '禁止', 'Git Diff': '需确认', 'Browser Screenshot': '需确认' }
    },
    {
      id: 'deployer-agent',
      name: 'Deployer',
      role: '预览与发布',
      engine: 'Claude Code',
      model: 'DeepSeek-V4-Pro',
      mode: 'Deploy',
      approval: '生产部署前确认',
      scope: '当前项目',
      state: 'waiting',
      skills: ['Shell', '构建', '预览', '产物归档'],
      tools: { 'Read File': '允许', 'Write File': '允许', Shell: '需确认', 'Git Diff': '允许', 'Browser Screenshot': '允许' }
    }
  ];

  const chatMeta = {
    orchestrator: ['Orchestrator', 'AgentHub', '前端重构任务', 'DeepSeek-V4-Pro', 'O', 'var(--role-orchestrator)'],
    builder: ['Builder', 'Claude Code', '前端实现', 'DeepSeek-V4-Pro', 'B', 'var(--role-builder)'],
    'agent-collab': ['Agent 协作群', 'TokenDance', 'B0 SQLite 迁移 · 4 Agents', 'DeepSeek-V4-Pro', 'A', 'linear-gradient(135deg,var(--role-orchestrator),var(--role-builder))'],
    deployer: ['Deployer', 'Claude Code', '部署配置', 'DeepSeek-V4-Pro', 'D', 'var(--role-deployer)'],
    reviewer: ['Reviewer', 'Claude Code', '代码审查', 'DeepSeek-V4-Pro', 'R', 'var(--role-reviewer)'],
    johnny: ['Johnny', 'TokenDance', '在线', '', 'J', 'linear-gradient(135deg, #2f8f73, #62b58b)'],
    trump: ['Trump', 'TokenDance', '离线 · 10:18', '', 'T', 'linear-gradient(135deg, #8f6b2f, #d0a14d)'],
    'project-ai': ['AI 游戏项目', '项目群聊', '深度研究团队 · 5 人', '运行', 'P', 'var(--surface-highest)'],
    'project-docs': ['文档重构', '项目群聊', '已完成', '运行', 'W', 'var(--surface-highest)']
  };

  const chatBodies = {
    orchestrator: `
      <div class="date-div">2026年6月6日 · 14:30</div>
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('orchestrator')} style="background:var(--role-orchestrator)">O</div><span class="msg-name">Orchestrator</span><span class="badge badge-thinking"><span class="dot"></span>编排中</span><span class="msg-time">14:31</span></div>
        <div class="msg-bubble"><div class="inline-title">任务拆解完成，共 3 个子任务</div><div class="inline-muted loose">已分派给 Builder（前端实现）、Reviewer（代码审查）、Deployer（部署配置），各 Agent 正在独立执行。</div></div>
      </div>
      ${routeDecisionBlock('fanout', 'Builder 负责实现，Reviewer 负责审查，Deployer 准备预览和部署配置。', 'Builder')}
      ${subagentBlock('frontend-refactor-builder', '拆分 App.tsx hooks', 'Builder', 'completed', '完成 useTopMenuConfig、useThreadNavigation、useSendRun 等 hooks 拆分。')}
      ${subagentBlock('review-hooks-boundary', '审查 hooks 边界', 'Reviewer', 'completed', '确认类型完整、状态边界清楚，没有阻塞项。')}
      ${childAgentBlock('deploy-static-preview', '生成静态预览', 'Deployer', 'running', '准备 Vite preview 和 deploy card。')}
    `,
    builder: builderAgentHistory(),
    'agent-collab': agentCollabHistory(),
    deployer: `
      <div class="date-div">2026年6月6日 · 14:48</div>
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('deployer')} style="background:var(--role-deployer)">D</div><span class="msg-name">Deployer</span><span class="badge badge-success"><span class="dot"></span>部署完成</span><span class="msg-time">14:48</span></div>
        <div class="deploy-card">
          <div class="deploy-head"><span class="badge badge-success"><span class="dot"></span>已就绪</span><span class="deploy-title">AgentHub Deploy · static</span></div>
          <div class="deploy-body">静态预览已生成，可以打开检查本轮 UI 收敛效果。</div>
          <div class="deploy-url-box"><span class="deploy-url">/agenthub-desktop/preview.html</span><div class="deploy-actions"><button class="btn btn-p tiny-btn" type="button" data-inspector-browser>预览</button><button class="btn btn-g tiny-btn" type="button" data-inspector-browser>打开</button></div></div>
        </div>
      </div>
    `,
    reviewer: `
      <div class="date-div">2026年6月6日 · 12:15</div>
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('reviewer')} style="background:var(--role-reviewer)">R</div><span class="msg-name">Reviewer</span><span class="badge badge-success"><span class="dot"></span>通过</span><span class="msg-time">12:15</span></div>
        <div class="msg-bubble"><div class="inline-title">代码审查已通过</div><div class="inline-muted loose">当前 hooks 拆分和部署配置没有阻塞项。建议继续把 IMBlockRenderer 抽象成 shared block contract。</div></div>
      </div>
    `,
    johnny: directMessages({
      date: '2026年6月6日 · 11:32',
      peer: ['Johnny', 'J', 'linear-gradient(135deg, #2f8f73, #62b58b)'],
      messages: [
        ['peer', '11:26', '我看下项目页和私聊入口，左侧最近消息放到一起会更像飞书。'],
        ['me', '11:28', '可以，Johnny 和 Trump 都按真人私聊处理。'],
        ['peer', '11:32', '输入框记得跟随对象，比如发送给 Johnny。']
      ]
    }),
    trump: directMessages({
      date: '2026年6月6日 · 10:18',
      peer: ['Trump', 'T', 'linear-gradient(135deg, #8f6b2f, #d0a14d)'],
      messages: [
        ['peer', '10:10', '云文档列表可以再收紧一点，不要做成大块卡片。'],
        ['me', '10:14', '收到，聊天内嵌页会按表格和轻量工具栏处理。'],
        ['peer', '10:18', '私聊入口也放最近消息里，别搞成单独页面。']
      ]
    }),
    'project-ai': projectChatMessages({
      date: '2026年6月4日 · 16:20',
      title: 'AI 游戏项目',
      summary: 'Researcher 正在汇总题材方向，Builder 已完成玩法拆解。完整运行、成员和产物在项目页查看。',
      messages: [
        ['Researcher', 'R', 'var(--role-researcher)', '14:10', '我把题材候选收敛到 3 个方向：赛博都市经营、二次元卡牌 Roguelite、AI NPC 剧情沙盒。'],
        ['Johnny', 'J', 'var(--role-builder)', '14:18', '优先看二次元卡牌 Roguelite，竞品矩阵里补上付费点和首日留存假设。'],
        ['Builder', 'B', 'var(--role-builder)', '14:25', '玩法拆解已写入 game-research-brief.md，下一步等 prototype checklist。']
      ]
    }),
    'project-docs': projectChatMessages({
      date: '2026年6月2日 · 12:20',
      title: '文档重构',
      summary: 'README、roadmap、handoff 已完成，Reviewer 正在做归档确认。完整归档产物在项目页查看。',
      messages: [
        ['Deployer', 'D', 'var(--role-deployer)', '11:48', 'docs-refactor-handoff.md 已生成，归档路径和最终文件清单同步完成。'],
        ['Reviewer', 'R', 'var(--role-reviewer)', '12:20', '我补了两条归档建议：保留变更来源，删除重复的旧入口说明。'],
        ['Demo User', 'D', 'var(--primary)', '12:24', '收到，确认后把这个项目标成已完成。']
      ]
    })
  };

  function agentCollabHistory() {
    return `
      <div class="date-div">2026年6月6日 · 14:50</div>
      <div class="user-msg-row">
        <div class="user-bubble">@AgentHub 帮我把 B0 SQLite 迁移这件事组织起来：Builder 出方案，Reviewer 查风险，Deployer 准备预览，最后给我一个能验收的结果。</div>
        <div class="user-avatar" ${profileAttrs('demo-user')}>D</div>
      </div>
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('orchestrator')} style="background:var(--role-orchestrator)">O</div><span class="msg-name">Orchestrator</span><span class="badge badge-thinking"><span class="dot"></span>编排中</span><span class="msg-time">14:51</span></div>
        <div class="msg-bubble">
          <div class="inline-title">已创建协作运行</div>
          <div class="inline-muted loose">我会把这次迁移按四段推进：代码定位、迁移生成、风险复核、预览验收。各 Agent 的过程会回写到这个群聊，避免你在私聊之间来回跳。</div>
        </div>
      </div>
      <div class="agent-block-row"><div class="agent-run-shell">
        <div class="run-session-card">
          <span class="run-session-mark">Run</span>
          <div>
            <strong>B0 SQLite 协作运行</strong>
            <span>Orchestrator · Builder · Reviewer · Deployer · DeepSeek-V4-Pro</span>
          </div>
          <em>run_collab_b0_1451</em>
        </div>
        ${agentTimeline([
          ['completed', 'route_decision', 'Orchestrator 分派任务', 'Builder 主实现，Reviewer 并行复核，Deployer 等待预览'],
          ['completed', 'child_agent', 'Builder 完成迁移草案', 'SQL、导航 hook、回滚边界已生成'],
          ['running', 'agent_task', 'Reviewer 复核风险', '检查历史消息回放、FTS 字段和审批记录'],
          ['pending', 'deploy', 'Deployer 准备预览', '等待 Reviewer 放行后更新静态预览']
        ])}
      </div></div>
      ${routeDecisionBlock('fanout', 'Builder 先产出迁移 SQL；Reviewer 只读复核 schema 风险；Deployer 暂不触碰发布，只准备预览检查清单。', 'Builder')}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('builder')} style="background:var(--role-builder)">B</div><span class="msg-name">Builder</span><span class="badge badge-success"><span class="dot"></span>已完成</span><span class="msg-time">14:54</span></div>
        <div class="msg-bubble">
          <div class="inline-title">迁移草案已写好</div>
          <div class="inline-muted loose">我保留了 thread、message block、tool event 三层结构。FTS 只索引可搜索摘要，审批和上下文使用保留 JSON block，避免回放丢状态。</div>
        </div>
      </div>
      ${runStepGroup({
        icon: 'B',
        title: 'Builder 产出 3 项变更',
        meta: '迁移 SQL、线程导航 hook、回滚说明',
        status: 'completed',
        open: true,
        body: `
          ${fileChangeCard('created', 'migrations/0007_chat_threads.sql', '+86', '-0')}
          ${fileChangeCard('modified', 'hooks/useThreadNavigation.ts', '+24', '-8')}
          ${fileChangeCard('created', 'docs/B0-SQLITE-ROLLBACK.md', '+31', '-0')}
        `
      })}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('reviewer')} style="background:var(--role-reviewer)">R</div><span class="msg-name">Reviewer</span><span class="badge badge-thinking"><span class="dot"></span>复核中</span><span class="msg-time">14:55</span></div>
        <div class="msg-bubble">
          <div class="inline-title">我先看两个风险点</div>
          <div class="inline-muted loose">第一是 FTS shadow table 是否会误收草稿；第二是历史消息 block 的 kind 在迁移后是否还能被 Desktop 正确渲染。</div>
        </div>
      </div>
      ${runStepGroup({
        icon: 'R',
        title: 'Reviewer 已检查 2 个风险',
        meta: 'FTS 字段边界通过，审批记录需要补一条验证用例',
        status: 'running',
        open: false,
        body: `
          ${toolUseCard('Read', 'completed', 'migrations/0007_chat_threads.sql', '确认 FTS5 只索引 thread_id、author、body 摘要字段。')}
          ${toolUseCard('rg', 'completed', 'approval|context_usage|tool_use', '确认结构化 block 在迁移后仍保留 kind 和 payload。')}
          ${subagentBlock('review-approval-replay', '补充审批回放验证', 'Reviewer', 'running', '检查 approval block 在历史消息中是否可恢复按钮状态。')}
        `
      })}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('deployer')} style="background:var(--role-deployer)">D</div><span class="msg-name">Deployer</span><span class="badge badge-primary"><span class="dot"></span>待命</span><span class="msg-time">14:56</span></div>
        <div class="msg-bubble">
          <div class="inline-title">预览检查清单已准备</div>
          <div class="inline-muted loose">我不会提前发布，只准备本地预览检查：历史消息回放、折叠步骤、云文档嵌入页、项目页入口和右侧概览。</div>
        </div>
      </div>
      ${runStepGroup({
        icon: 'D',
        title: 'Deployer 准备 4 项验收',
        meta: '本地预览、截图检查、交互验证、产物列表',
        status: 'pending',
        open: false,
        body: `
          ${toolUseCard('Shell', 'pending', 'pnpm dev --host 127.0.0.1 --port 5176', '确认 demo 预览服务可访问。')}
          ${toolUseCard('Browser', 'pending', '/agenthub-desktop/preview.html', '截图验证协作群、Builder 私聊和右侧概览。')}
        `
      })}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('orchestrator')} style="background:var(--role-orchestrator)">O</div><span class="msg-name">Orchestrator</span><span class="badge badge-success"><span class="dot"></span>汇总</span><span class="msg-time">14:58</span></div>
        <div class="msg-bubble">
          <div class="inline-title">当前协作状态</div>
          <div class="inline-muted loose">Builder 已交付迁移草案；Reviewer 正在补审批回放验证；Deployer 已准备预览清单但未发布。下一步等 Reviewer 结论后进入预览验收。</div>
        </div>
      </div>
      ${contextUsageBlock('协作运行 / DeepSeek-V4-Pro', 51200, 8700, 128000, 0.44)}
      ${resultBlock(true, '协作进度 78% · Builder 完成 · Reviewer 复核中 · Deployer 待命 · 待办 1 项')}
    `;
  }

  const inspectorState = {
    'agent-collab': {
      title: '协作监控',
      todoTitle: 'B0 SQLite 协作运行',
      tasks: [
        ['done', 'Orchestrator 分派任务'],
        ['done', 'Builder 生成迁移草案'],
        ['active', 'Reviewer 补审批回放验证'],
        ['todo', 'Deployer 执行预览验收']
      ],
      kicker: '协作产物',
      final: ['md', 'B0-SQLITE-COLLAB-SUMMARY.md'],
      files: [['sql', 'migrations/0007_chat_threads.sql'], ['md', 'docs/B0-SQLITE-ROLLBACK.md'], ['md', 'review-approval-replay.md']]
    },
    builder: {
      title: '概览',
      todoTitle: 'B0 SQLite 迁移',
      tasks: [
        ['done', '梳理现有会话表与消息索引'],
        ['done', '确认 FTS5 搜索字段边界'],
        ['active', '生成迁移顺序与回滚脚本'],
        ['todo', '补充性能验证清单']
      ],
      kicker: 'Builder 工作目录',
      final: ['sql', 'sqlite-migration-plan.md'],
      files: [['db', 'migrations/0007_chat_threads.sql'], ['ts', 'hooks/useThreadNavigation.ts'], ['md', 'B0-SQLITE-RISKS.md']]
    },
    deployer: {
      title: '部署监控',
      todoTitle: '静态预览发布',
      tasks: [
        ['done', '生成 Vite 预览构建'],
        ['done', '检查 desktop 路由可访问'],
        ['active', '等待视觉验收确认'],
        ['todo', '同步 demo handoff']
      ],
      kicker: 'Deployer 产物',
      final: ['link', '/agenthub-desktop/preview.html'],
      files: [['html', 'desktop/index.html'], ['css', 'desktop/styles.css'], ['js', 'desktop/app.js']]
    },
    orchestrator: {
      title: '概览',
      todoTitle: '前端重构任务',
      tasks: [
        ['done', 'Create Builder workspace with project scaffold'],
        ['done', 'Refactor edge_manager to support sidecar'],
        ['done', 'Create Deployer preview route'],
        ['active', 'Updating all callers of start()']
      ],
      kicker: '默认工作目录',
      final: ['md', 'SESSION-HANDOFF-2026-06-05.md'],
      files: [['git', '.gitignore'], ['md', 'AGENTS.md'], ['md', 'README.md'], ['md', 'roadmap.md']]
    },
    reviewer: {
      title: '审查监控',
      todoTitle: '代码审查',
      tasks: [
        ['done', '检查 hooks 拆分边界'],
        ['done', '确认 composer 交互无回归'],
        ['done', '复核 design token 使用'],
        ['active', '等待下一轮差异审查']
      ],
      kicker: 'Reviewer 记录',
      final: ['md', 'review-summary.md'],
      files: [['ts', 'App.tsx'], ['ts', 'hooks/useSendRun.ts'], ['md', 'review-notes.md']]
    },
    'project-ai': {
      title: '项目监控',
      todoTitle: 'AI 游戏项目',
      tasks: [
        ['done', '完成竞品玩法拆解'],
        ['active', 'Researcher 汇总题材方向'],
        ['todo', '生成 prototype checklist']
      ],
      kicker: '项目产物',
      final: ['md', 'game-research-brief.md'],
      files: [['xlsx', '竞品矩阵.xlsx'], ['md', '玩法拆解.md'], ['md', 'prototype-tasks.md']]
    },
    'project-docs': {
      title: '归档监控',
      todoTitle: '文档重构',
      tasks: [
        ['done', 'README 结构更新'],
        ['done', 'roadmap 归档完成'],
        ['done', 'handoff 文档生成'],
        ['active', '等待归档确认']
      ],
      kicker: '归档产物',
      final: ['md', 'docs-refactor-handoff.md'],
      files: [['md', 'README.md'], ['md', 'roadmap.md'], ['md', 'CHANGELOG.md']]
    }
  };

  function builderAgentHistory() {
    return `
      <div class="date-div">2026年6月6日 · 14:42</div>
      <div class="user-msg-row">
        <div class="user-bubble">帮我给 AgentHub Desktop 做 B0 SQLite 迁移方案。要先看现有消息模型和索引路径，输出迁移 SQL、回滚点和需要验证的 UI 历史消息块。</div>
        <div class="user-avatar" ${profileAttrs('demo-user')}>D</div>
      </div>
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('builder')} style="background:var(--role-builder)">B</div><span class="msg-name">Builder</span><span class="badge badge-thinking"><span class="dot"></span>运行中</span><span class="msg-time">14:43</span></div>
        <div class="msg-bubble"><div class="inline-title">收到，我会先做运行隔离和代码定位</div><div class="inline-muted loose">这次任务会按真实执行流推进：建立 worktree、加载调试和验证 skill、读取消息块类型、搜索 SQLite/FTS 入口，再生成迁移草案。</div></div>
      </div>
      <div class="agent-block-row"><div class="agent-run-shell">
        <div class="run-session-card">
          <span class="run-session-mark">Run</span>
          <div>
            <strong>B0 SQLite 迁移任务</strong>
            <span>DeepSeek-V4-Pro · Claude Code · workspace-write · isolated worktree</span>
          </div>
          <em>run_b0_sqlite_1849</em>
        </div>
        ${agentTimeline([
          ['completed', 'session_init', '初始化会话', '模型、工具权限和当前项目上下文已加载'],
          ['completed', 'worktree', '创建隔离 worktree', 'AgentHub/.worktrees/b0-sqlite'],
          ['completed', 'skill', '加载 skill', 'systematic-debugging · verification-before-completion'],
          ['running', 'route_decision', '进入代码定位阶段', '读取消息模型和 SQLite 索引入口']
        ])}
      </div></div>
      ${thinkingBlock('正在分析当前 Desktop 消息模型、Edge Server 会话表和本地缓存边界。需要避免把搜索索引和用户草稿放进同一事务。', true, true)}
      ${runStepGroup({
        icon: '>',
        title: '已运行 3 条命令',
        meta: '读取消息模型、搜索结构化块、定位 SQLite/FTS 入口',
        status: 'completed',
        open: false,
        body: `
          ${toolUseCard('Read', 'completed', 'app/desktop/src/components/ChatView.types.ts', '读取 MessageBlock 联合类型和 ToolResultBlock 子类型。')}
          ${toolUseCard('rg', 'completed', 'MessageBlock|tool_use|context_usage|approval', '确认 Desktop 历史消息里会出现的结构化块类型。')}
          ${toolUseCard('rg', 'completed', 'thread_messages|chat_messages|fts|sqlite', '定位 Hub/Edge/Desktop 侧的消息持久化和搜索入口。')}
        `
      })}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('builder')} style="background:var(--role-builder)">B</div><span class="msg-name">Builder</span><span class="badge badge-success"><span class="dot"></span>定位完成</span><span class="msg-time">14:49</span></div>
        <div class="msg-bubble">
          <div class="inline-title">找到迁移边界</div>
          <div class="inline-muted loose">消息正文、工具调用、文件变更、审批、上下文使用和子 Agent 事件需要保留 block kind。搜索只走 text/code/status/citation 的摘要字段，其他结构保持 JSON。</div>
        </div>
      </div>
      ${subagentBlock('review-b0-migration', 'Reviewer 复核 schema 风险', 'Reviewer', 'running', '检查历史消息、附件索引、搜索回放和审批记录是否会被迁移破坏。')}
      ${routeDecisionBlock('continue', 'Builder 继续产出迁移 SQL；Reviewer 并行复核风险；Browser QA 等待 UI 历史消息块验证。', 'Builder')}
      ${contextUsageBlock('DeepSeek / DeepSeek-V4-Pro', 38400, 6200, 128000, 0.31)}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('builder')} style="background:var(--role-builder)">B</div><span class="msg-name">Builder</span><span class="badge badge-thinking"><span class="dot"></span>写入中</span><span class="msg-time">14:53</span></div>
        <div class="msg-bubble">
          <div class="inline-title">生成迁移草案</div>
          <div class="inline-muted loose">我会新增线程表、消息块表和 FTS shadow index。回滚点放在切换查询路径之前，避免旧历史消息不可读。</div>
        </div>
      </div>
      ${runStepGroup({
        icon: 'E',
        title: '已编辑 2 个文件',
        meta: '生成迁移 SQL，并把线程导航切到新的 updated_at 顺序',
        status: 'completed',
        open: true,
        body: `
          ${fileChangeCard('created', 'migrations/0007_chat_threads.sql', '+86', '-0')}
          ${fileChangeCard('modified', 'hooks/useThreadNavigation.ts', '+24', '-8')}
          <div class="diff-card agent-history-diff">
            <div class="diff-header">${fileIcon('sql')} migrations/0007_chat_threads.sql <span class="diff-stat">+86 -0</span></div>
            <div class="diff-line diff-add">CREATE TABLE chat_threads (id TEXT PRIMARY KEY, title TEXT NOT NULL, updated_at INTEGER NOT NULL);</div>
            <div class="diff-line diff-add">CREATE VIRTUAL TABLE chat_messages_fts USING fts5(thread_id, author, body, tokenize='unicode61');</div>
            <div class="diff-line diff-add">CREATE INDEX idx_chat_threads_updated ON chat_threads(updated_at DESC);</div>
          </div>
        `
      })}
      ${approvalMiniCard('approval_b0_sqlite_write', 'Write File', 'medium', '生成迁移 SQL 和导航 hook 更新，需要写入工作区文件。')}
      ${runStepGroup({
        icon: 'T',
        title: '已验证历史消息渲染',
        meta: 'ChatView snapshot、timeline 展开态、回滚说明均通过',
        status: 'completed',
        open: false,
        body: toolUseCard('Shell', 'completed', 'pnpm test ChatView --runInBand', '验证历史消息块、timeline snapshot 和回滚说明渲染。')
      })}
      ${childAgentBlock('browser-qa-b0', 'Browser QA 截图验证', 'Browser QA', 'completed', 'Desktop 历史消息中 thinking、tool、subagent、diff、approval 块均可见，左边缘已按消息列对齐。')}
      <div class="msg agent">
        <div class="msg-header"><div class="msg-av" ${profileAttrs('builder')} style="background:var(--role-builder)">B</div><span class="msg-name">Builder</span><span class="badge badge-success"><span class="dot"></span>完成</span><span class="msg-time">14:57</span></div>
        <div class="msg-bubble">
          <div class="inline-title">迁移方案已完成</div>
          <div class="inline-muted loose">产物包括迁移 SQL、线程导航 hook 调整、回滚说明和验证清单。下一步交给 Reviewer 做风险复核，确认后再由 Deployer 做预览发布。</div>
        </div>
      </div>
      ${resultBlock(true, '输入 38.4k · 输出 6.2k · 工具 7 次 · 子 Agent 2 个 · 耗时 8m12s')}
    `;
  }

  function agentTimeline(items) {
    return `<section class="agent-timeline" aria-label="Agent run timeline">
      <div class="agent-timeline-head"><strong>运行时间线</strong><span>${items.length} items</span></div>
      <ol>
        ${items.map(([status, kind, label, meta]) => `<li class="${status}">
          <span class="timeline-marker ${escapeHtml(kind)}"></span>
          <div><strong>${escapeHtml(label)}</strong><small>${escapeHtml(meta)}</small></div>
          <em>${escapeHtml(statusLabel(status))}</em>
        </li>`).join('')}
      </ol>
    </section>`;
  }

  function runStepGroup({ icon, title, meta, status = 'completed', open = false, body }) {
    return `<div class="agent-block-row">
      <section class="run-step ${status} ${open ? 'is-open' : ''}" data-run-step>
        <button class="run-step-toggle" type="button" aria-expanded="${open ? 'true' : 'false'}" data-run-toggle>
          <span class="run-step-icon">${escapeHtml(icon)}</span>
          <span class="run-step-copy"><strong>${escapeHtml(t(title))}</strong><small>${escapeHtml(t(meta))}</small></span>
          <span class="run-step-status">${escapeHtml(statusLabel(status))}</span>
          <span class="run-step-chevron">⌄</span>
        </button>
        <div class="run-step-detail">
          <div class="run-step-detail-inner">${body}</div>
        </div>
      </section>
    </div>`;
  }

  function thinkingBlock(content, active, open = false) {
    return runStepGroup({
      icon: 'T',
      title: t(active ? '深度思考' : '思考完成'),
      meta: t(active ? '正在分析 schema 边界和回滚风险' : '推理内容已折叠'),
      status: active ? 'running' : 'completed',
      open,
      body: `<div class="agent-detail-block thinking-block is-nested">
        <div class="detail-block-head"><strong>${t(active ? '当前推理' : '推理摘要')}</strong><em>${statusLabel(active ? 'running' : 'completed')}</em></div>
        <p>${escapeHtml(t(content))}</p>
      </div>`
    });
  }

  function toolUseCard(name, status, target, summary) {
    return `<div class="tool-card agent-tool-card ${status}">
      <div class="tool-icon">${toolGlyph(name)}</div>
      <div class="tool-main"><div class="tool-name">${escapeHtml(name)}</div><div class="tool-path">${escapeHtml(target)}</div><p>${escapeHtml(t(summary))}</p></div>
      <span class="tool-status ${status}">${escapeHtml(statusLabel(status))}</span>
    </div>`;
  }

  function contextUsageBlock(model, input, output, limit, cost) {
    const total = input + output;
    const percent = Math.round((total / limit) * 100);
    return `<div class="agent-block-row"><div class="agent-detail-block context-usage-block" style="--usage-percent:${percent}%">
      <div class="detail-block-head"><strong>${t('上下文使用')}</strong><em>${percent}%</em></div>
      <div class="context-bar"><span></span></div>
      <div class="context-stats"><span>input <strong>${formatNumber(input)}</strong></span><span>output <strong>${formatNumber(output)}</strong></span><span>limit <strong>${formatNumber(limit)}</strong></span><span>cost <strong>$${cost.toFixed(2)}</strong></span></div>
      <small>${escapeHtml(t(model))}</small>
    </div></div>`;
  }

  function subagentBlock(id, title, worker, status, summary) {
    return `<div class="agent-block-row"><div class="agent-detail-block subagent-block ${status}">
      <div class="detail-block-head"><span class="block-kind">Subagent Task</span><strong>${escapeHtml(t(title))}</strong><em>${escapeHtml(statusLabel(status))}</em></div>
      <p>${escapeHtml(t(summary))}</p>
      <div class="block-meta"><code>${escapeHtml(id)}</code><span>worker: ${escapeHtml(worker)}</span></div>
    </div></div>`;
  }

  function childAgentBlock(id, title, agent, status, summary) {
    return `<div class="agent-block-row"><div class="agent-detail-block child-agent-block ${status}">
      <div class="detail-block-head"><span class="block-kind">Child Agent</span><strong>${escapeHtml(t(title))}</strong><em>${escapeHtml(statusLabel(status))}</em></div>
      <p>${escapeHtml(t(summary))}</p>
      <div class="block-meta"><code>${escapeHtml(id)}</code><span>${escapeHtml(agent)}</span><span>parent: run_b0_sqlite_1849</span></div>
    </div></div>`;
  }

  function routeDecisionBlock(action, summary, nextWorker) {
    return `<div class="agent-block-row"><div class="agent-detail-block route-block">
      <div class="detail-block-head"><span class="block-kind">Route Decision</span><strong>${escapeHtml(action)}</strong><em>${escapeHtml(nextWorker)}</em></div>
      <p>${escapeHtml(t(summary))}</p>
    </div></div>`;
  }

  function fileChangeCard(action, path, additions, deletions) {
    return `<div class="file-change-card">
      ${fileIcon(path.split('.').pop() || 'md')}
      <span>${escapeHtml(action)}</span>
      <code>${escapeHtml(path)}</code>
      <em class="add">${escapeHtml(additions)}</em>
      <em class="del">${escapeHtml(deletions)}</em>
      <button type="button">Review</button>
    </div>`;
  }

  function approvalMiniCard(id, tool, risk, reason) {
    return `<div class="agent-block-row"><div class="approval-card agent-approval-card">
      <div class="approval-title">${t('部署/写入审批')} <span class="badge badge-warning">${escapeHtml(riskLabel(risk))}</span></div>
      <div class="approval-body"><strong>${escapeHtml(tool)}</strong> · ${escapeHtml(t(reason))}<br><code>${escapeHtml(id)}</code></div>
      <div class="approval-actions"><button class="btn btn-p approval-approve">${t('批准')}</button><button class="btn btn-d approval-deny">${t('拒绝')}</button></div>
    </div></div>`;
  }

  function resultBlock(success, summary) {
    return `<div class="agent-block-row"><div class="agent-detail-block result-block ${success ? 'completed' : 'failed'}">
      <div class="detail-block-head"><strong>${t(success ? '运行结果' : '运行失败')}</strong><em>${statusLabel(success ? 'completed' : 'failed')}</em></div>
      <p>${escapeHtml(t(summary))}</p>
    </div></div>`;
  }

  function toolGlyph(name) {
    return ({ Read: 'R', rg: 'G', Shell: '>', Write: 'W', Edit: 'E' }[name] || name.slice(0, 1).toUpperCase());
  }

  function statusLabel(status) {
    const zh = ({ pending: '待执行', running: '运行中', draining: '收尾中', completed: '完成', failed: '失败' }[status] || status);
    const en = ({ pending: 'Pending', running: 'Running', draining: 'Finishing', completed: 'Done', failed: 'Failed' }[status] || status);
    return locale === 'en' ? en : zh;
  }

  function riskLabel(risk) {
    const zh = ({ low: '低风险', medium: '中风险', high: '高风险', critical: '关键风险' }[risk] || risk);
    const en = ({ low: 'Low risk', medium: 'Medium risk', high: 'High risk', critical: 'Critical risk' }[risk] || risk);
    return locale === 'en' ? en : zh;
  }

  function formatNumber(value) {
    return new Intl.NumberFormat('en-US').format(value);
  }

  function projectChatMessages(project) {
    return `
      <div class="date-div">${escapeHtml(project.date)}</div>
      ${project.messages.map(([name, avatar, color, time, text]) => `
        <div class="msg agent">
          <div class="msg-header"><div class="msg-av" ${profileAttrs(profileIdForName(name))} style="background:${color}">${escapeHtml(avatar)}</div><span class="msg-name">${escapeHtml(name)}</span><span class="msg-time">${escapeHtml(time)}</span></div>
          <div class="msg-bubble">${escapeHtml(text)}</div>
        </div>
      `).join('')}
    `;
  }

  function directMessages(thread) {
    const [peerName, peerAvatar, peerColor] = thread.peer;
    return `
      <div class="date-div">${escapeHtml(thread.date)}</div>
      ${thread.messages.map(([side, time, text]) => side === 'me' ? `
        <div class="user-msg-row">
          <div class="user-bubble">${escapeHtml(text)}</div>
          <div class="user-avatar" ${profileAttrs('demo-user')}>D</div>
        </div>
      ` : `
        <div class="msg agent human-msg">
          <div class="msg-header"><div class="msg-av" ${profileAttrs(profileIdForName(peerName))} style="background:${peerColor}">${escapeHtml(peerAvatar)}</div><span class="msg-name">${escapeHtml(peerName)}</span><span class="msg-time">${escapeHtml(time)}</span></div>
          <div class="msg-bubble">${escapeHtml(text)}</div>
        </div>
      `).join('')}
    `;
  }

  function setActiveRail(page) {
    document.querySelectorAll('.rail-icon').forEach(icon => icon.classList.toggle('active', icon.dataset.page === page));
  }

  function setActiveSidebar(item) {
    document.querySelectorAll('.sidebar-item').forEach(row => row.classList.remove('active'));
    item?.classList.add('active');
    item?.classList.remove('unread');
  }

  function bindChatShell() {
    transcript = document.getElementById('transcript');
    pinSlot = document.getElementById('pinSlot');
    composerInput = document.getElementById('composerInput');
    sendBtn = document.getElementById('sendBtn');
    composerInput?.setAttribute('placeholder', '发消息给 AgentHub');

    sendBtn?.addEventListener('click', () => {
      const text = composerInput.value.trim();
      if (!text) return;
      transcript.insertAdjacentHTML('beforeend', `<div class="user-msg-row"><div class="user-bubble">${escapeHtml(text)}</div><div class="user-avatar" ${profileAttrs('demo-user')}>D</div></div>`);
      composerInput.value = '';
      updateSidebarPreview(currentChatId, text);
      refreshSelectableCards(transcript);
      transcript.scrollTop = transcript.scrollHeight;
    });

    composerInput?.addEventListener('keydown', event => {
      if (event.key === 'Enter' && !event.shiftKey) {
        event.preventDefault();
        sendBtn.click();
      }
    });

    document.querySelectorAll('.approval-approve').forEach(btn => {
      btn.addEventListener('click', () => {
        btn.closest('.approval-card').querySelector('.approval-actions').innerHTML = `<span class="badge badge-success"><span class="dot"></span>${t('已批准')}</span>`;
      });
    });
    document.querySelectorAll('.approval-deny').forEach(btn => {
      btn.addEventListener('click', () => {
        btn.closest('.approval-card').querySelector('.approval-actions').innerHTML = `<span class="badge badge-danger"><span class="dot"></span>${t('已拒绝')}</span>`;
      });
    });
  }

  function renderChat(chatId = 'builder', pane = 'messages') {
    currentChatId = chatId;
    currentChatPane = pane;
    inspectorPreviewFile = null;
    closeCardContextMenu();
    clearSelection();
    app.classList.add('is-chat');
    app.classList.remove('is-workbench');
    app.classList.remove('inspector-preview');
    app.classList.toggle('is-dm', isDirectMessage(chatId));
    main.classList.remove('workbench-mode');
    main.innerHTML = initialChatShell;
    bindChatShell();

    const [title, kind, thread, model, avatar, color] = chatMeta[chatId] || chatMeta.orchestrator;
    const titleEl = document.querySelector('.workspace-title');
    const kindEl = document.querySelector('.workspace-kind');
    const threadEl = document.querySelector('.workspace-thread');
    if (titleEl) titleEl.textContent = title;
    if (kindEl) kindEl.textContent = kind;
    if (threadEl) threadEl.textContent = thread;
    const modelBadge = document.querySelector('.workspace-model');
    if (modelBadge) {
      modelBadge.textContent = model;
      modelBadge.hidden = !model;
    }
    composerInput?.setAttribute('placeholder', locale === 'en' ? `Message ${title}` : `发送给 ${title}`);
    const av = document.querySelector('.workspace-agent-av');
    if (av) {
      av.textContent = avatar;
      av.style.background = color;
      av.dataset.profile = profileIdForName(title) || chatId;
      av.setAttribute('role', 'button');
      av.setAttribute('tabindex', '0');
      av.setAttribute('aria-haspopup', 'dialog');
      av.setAttribute('aria-label', locale === 'en' ? `View ${title} profile` : `查看 ${title} 资料`);
    }
    syncChatTabs(chatId, pane);
    renderPinnedAnnouncement(chatId, pane);

    renderChatPane(chatId, pane);
    renderInspector(chatId);
    setInspectorMode('overview');
    transcript.scrollTop = 0;
    applyLocale();
  }

  function renderPinnedAnnouncement(chatId, pane = 'messages') {
    if (!pinSlot) return;
    const pin = pinnedAnnouncementData(chatId);
    const visible = pane === 'messages' && pin && !dismissedPins.has(chatId);
    pinSlot.hidden = !visible;
    pinSlot.innerHTML = visible ? pinnedAnnouncement(pin) : '';
  }

  function pinnedAnnouncementData(chatId) {
    const pins = {
      builder: {
        title: 'Builder',
        text: '前端重构任务已置顶，Builder 正在整理 B0 SQLite 迁移方案，Reviewer 和 Deployer 后续跟进验收。',
        by: 'Demo User'
      },
      orchestrator: {
        title: 'Orchestrator',
        text: '前端重构任务进行中，3 个子任务已分派，当前等待 Builder 输出迁移顺序和回滚脚本。',
        by: 'Demo User'
      },
      'project-ai': {
        title: 'AI 游戏项目',
        text: 'Researcher 正在汇总题材方向，Builder 已完成玩法拆解。完整运行、成员和产物在项目页查看。',
        by: 'Demo User',
        action: 'project'
      },
      'project-docs': {
        title: '文档重构',
        text: 'README、roadmap、handoff 已完成，Reviewer 正在做归档确认。完整归档产物在项目页查看。',
        by: 'Demo User',
        action: 'project'
      }
    };
    return pins[chatId] || null;
  }

  function pinnedAnnouncement(pin) {
    const actionAttr = pin.action === 'project' ? ' data-open-projects' : '';
    const pinnedBy = locale === 'en' ? `Pinned by ${pin.by}` : `由 ${pin.by} 置顶`;
    const openPinned = locale === 'en' ? 'Open pinned item' : '打开置顶内容';
    return `<div class="pinned-announcement">
      <div class="pin-mark">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><path d="M12 19V5"/><path d="m6 11 6-6 6 6"/></svg>
      </div>
      <div class="pin-copy">
        <div class="pin-line"><strong>${escapeHtml(t(pin.title))}:</strong><span>${escapeHtml(t(pin.text))}</span></div>
        <div class="pin-meta">${escapeHtml(pinnedBy)}</div>
      </div>
      <button class="pin-action" type="button"${actionAttr} title="${escapeHtml(openPinned)}" aria-label="${escapeHtml(openPinned)}">
        <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M9 18h8a2 2 0 0 0 2-2V8"/><path d="M15 6h4v4"/><path d="m19 6-9 9"/><path d="M5 6v14h14"/></svg>
      </button>
      <button class="pin-action muted" type="button" title="关闭置顶" aria-label="关闭置顶" data-dismiss-announcement>
        ${closeIcon()}
      </button>
    </div>`;
  }

  function renderChatPane(chatId, pane = 'messages') {
    const composer = document.querySelector('.composer');
    transcript.classList.toggle('embedded-transcript', pane !== 'messages');
    composer?.classList.toggle('is-hidden', pane !== 'messages');

    if (pane === 'docs') {
      transcript.innerHTML = chatDocsPane(chatId);
      refreshSelectableCards();
      return;
    }
    if (pane === 'project') {
      transcript.innerHTML = chatProjectPane(chatId);
      refreshSelectableCards();
      return;
    }
    if (chatBodies[chatId]) transcript.innerHTML = chatBodies[chatId];
    refreshSelectableCards();
  }

  function isDirectMessage(chatId) {
    return chatId === 'johnny' || chatId === 'trump';
  }

  function updateSidebarPreview(chatId, text) {
    const row = Array.from(document.querySelectorAll('.sidebar-item[data-chat]')).find(item => item.dataset.chat === chatId);
    if (!row) return;
    const preview = row.querySelector('.sidebar-sub');
    const time = row.querySelector('.sidebar-time');
    preview.textContent = text;
    time.textContent = t('刚刚');
    row.closest('.sidebar-scroll')?.prepend(row);
  }

  function syncChatTabs(chatId, pane = 'messages') {
    const dm = isDirectMessage(chatId);
    document.querySelectorAll('.workspace-tab').forEach(tab => {
      const tabPane = tab.dataset.pane || (tab.textContent.includes('消息') ? 'messages' : tab.textContent.includes('云文档') ? 'docs' : '');
      tab.hidden = dm && tabPane !== 'messages';
      tab.classList.toggle('active', tabPane === pane);
    });
    const projectTab = document.querySelector('.workspace-tab.icon-only');
    if (!projectTab) return;
    const isProject = chatId.startsWith('project-');
    projectTab.classList.toggle('project-tab', isProject);
    projectTab.classList.toggle('active', pane === 'project');
    projectTab.dataset.openProject = isProject ? chatId : '';
    projectTab.dataset.pane = isProject ? 'project' : 'new';
    projectTab.title = isProject ? '打开项目页' : '新建频道';
    projectTab.setAttribute('aria-label', projectTab.title);
    projectTab.innerHTML = isProject
      ? '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><rect x="3" y="4" width="18" height="16" rx="2"/><path d="M8 4v16M3 9h18"/></svg>项目'
      : '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M12 5v14M5 12h14"/></svg>';
  }

  function chatDocsPane(chatId) {
    const docs = {
      builder: [
        ['md', 'B0 SQLite 迁移方案.md', 'Builder', '今天 14:49', '项目产物'],
        ['sql', 'migrations/0007_chat_threads.sql', 'Builder', '今天 14:42', '工作文件'],
        ['md', 'B0-SQLITE-RISKS.md', 'Reviewer', '今天 14:36', '风险清单']
      ],
      deployer: [
        ['html', 'desktop/index.html', 'Deployer', '今天 14:48', '预览入口'],
        ['css', 'desktop/styles.css', 'Deployer', '今天 14:47', '样式产物'],
        ['js', 'desktop/app.js', 'Deployer', '今天 14:46', '交互脚本']
      ],
      reviewer: [
        ['md', 'review-summary.md', 'Reviewer', '今天 12:15', '审查结论'],
        ['md', 'review-notes.md', 'Reviewer', '今天 12:06', '审查记录']
      ],
      orchestrator: [
        ['md', 'SESSION-HANDOFF-2026-06-05.md', 'Orchestrator', '今天 14:32', '交接文档'],
        ['md', 'roadmap.md', 'Orchestrator', '今天 14:28', '路线图']
      ],
      'project-ai': [
        ['md', 'game-research-brief.md', 'Researcher', '6月4日 16:20', '研究简报'],
        ['xlsx', '竞品矩阵.xlsx', 'Johnny', '6月4日 15:42', '数据表格'],
        ['md', 'prototype-tasks.md', 'Builder', '6月4日 14:25', '原型清单']
      ],
      'project-docs': [
        ['md', 'docs-refactor-handoff.md', 'Deployer', '6月2日 12:20', '归档交接'],
        ['md', 'README.md', 'Builder', '6月2日 11:54', '入口文档'],
        ['md', 'roadmap.md', 'Reviewer', '6月2日 11:36', '归档路线']
      ]
    };
    const rows = docs[chatId] || [];
    return `<section class="embedded-pane docs-embedded">
      <div class="embedded-toolbar">
        <input class="embedded-search" type="search" placeholder="搜索当前聊天里的文档、文件和纪要" aria-label="搜索当前聊天里的文档、文件和纪要">
        <div class="embedded-actions">
          <button type="button">新建</button>
          <button type="button">上传</button>
        </div>
      </div>
      ${rows.length ? `<div class="embedded-table">
        <div class="embedded-table-head"><span>标题</span><span>发送者</span><span>时间</span><span>来源</span><span></span></div>
        ${rows.map(([type, title, owner, time, source]) => `<button class="embedded-row" type="button">
          <span class="embedded-title">${fileIcon(type, title)}<strong>${escapeHtml(title)}</strong></span>
          <span>${escapeHtml(owner)}</span>
          <span>${escapeHtml(time)}</span>
          <span>${escapeHtml(source)}</span>
          <span class="embedded-more">...</span>
        </button>`).join('')}
      </div>` : emptyState('empty', '暂无云文档', '这个聊天还没有共享文档、纪要或文件。', '新建文档')}
    </section>`;
  }

  function chatProjectPane(chatId) {
    const project = chatProjectData(chatId);
    if (!project) {
      return `<section class="embedded-pane">${emptyState('missing', '没有关联项目', '当前对话不是项目群聊，暂时没有可展开的项目结构。', '返回消息')}</section>`;
    }
    return `<section class="embedded-pane project-embedded">
      <div class="embedded-project-head">
        <div>
          <h2>${escapeHtml(project.name)}</h2>
          <p>${escapeHtml(project.desc)}</p>
        </div>
        <span>${escapeHtml(project.status)}</span>
      </div>
      <div class="embedded-project-members">${project.members.map(name => `<span>${escapeHtml(name)}</span>`).join('')}</div>
      <div class="embedded-project-grid">
        <section>
          <div class="section-title-row"><h3>运行</h3><span>${escapeHtml(project.meta)}</span></div>
          ${project.runs.map(([name, state, owner, meta]) => `<button class="project-run" type="button"><span class="state ${stateClass(state)}"></span><strong>${escapeHtml(name)}</strong><small>${escapeHtml(owner)}</small><em>${escapeHtml(meta)}</em></button>`).join('')}
        </section>
        <section>
          <div class="section-title-row"><h3>产物</h3><span>${project.files.length} files</span></div>
          ${project.files.map(([type, name]) => `<button class="project-artifact" type="button">${fileIcon(type, name)}<span>${escapeHtml(name)}</span></button>`).join('')}
        </section>
        <section class="project-task-section">
          <div class="section-title-row"><h3>任务</h3><span>${project.tasks.length} open</span></div>
          <div class="project-task-list">
            ${project.tasks.map(projectTaskRow).join('')}
          </div>
        </section>
        <section class="project-feed">
          <div class="section-title-row"><h3>动态</h3><span>最近更新</span></div>
          ${project.feed.map(([time, text]) => `<div class="feed-row"><time>${escapeHtml(time)}</time><span>${escapeHtml(text)}</span></div>`).join('')}
        </section>
      </div>
    </section>`;
  }

  function projectTaskRow([title, owner, due, state, priority]) {
    return `<button class="project-task-row" type="button">
      <span class="task-check ${stateClass(state)}"></span>
      <span class="project-task-title">${escapeHtml(title)}</span>
      <span class="project-task-owner">${escapeHtml(owner)}</span>
      <span class="project-task-due">${escapeHtml(due)}</span>
      <em>${escapeHtml(priority)}</em>
    </button>`;
  }

  function chatProjectData(chatId) {
    const data = {
      'project-ai': {
        name: 'AI 游戏项目',
        desc: '深度研究团队 · 5 人 · 题材研究和原型拆解',
        status: '研究中',
        meta: '3 runs',
        members: ['Demo User', 'Johnny', 'Trump', 'Builder', 'Researcher'],
        runs: [['题材方向研究', '运行中', 'Researcher', '35%'], ['玩法拆解', '已完成', 'Builder', '8 docs'], ['原型清单', '排队中', 'Orchestrator', '待启动']],
        tasks: [['补齐竞品付费点矩阵', 'Johnny', '今天 22:00', '运行中', 'P0'], ['生成 prototype checklist', 'Builder', '明天 18:00', '排队中', 'P1'], ['确认题材方向评审材料', 'Demo User', '6月9日', '排队中', 'P1']],
        files: [['md', 'game-research-brief.md'], ['xlsx', '竞品矩阵.xlsx'], ['md', 'prototype-tasks.md']],
        feed: [['16:20', 'Researcher 更新游戏题材方向'], ['15:42', 'Johnny 上传竞品矩阵'], ['14:25', 'Builder 完成玩法拆解']]
      },
      'project-docs': {
        name: '文档重构',
        desc: 'README、roadmap、handoff 归档收敛',
        status: '待归档确认',
        meta: '12 docs',
        members: ['Demo User', 'Johnny', 'Reviewer'],
        runs: [['README 结构更新', '已完成', 'Builder', '12 files'], ['Handoff 生成', '已完成', 'Deployer', '3 docs'], ['归档审查', '运行中', 'Reviewer', '72%']],
        tasks: [['确认旧入口删除范围', 'Reviewer', '今天 20:00', '运行中', 'P0'], ['补齐 README 导航截图', 'Johnny', '明天 12:00', '排队中', 'P1'], ['归档 handoff 到项目知识库', 'Demo User', '6月8日', '排队中', 'P2']],
        files: [['md', 'docs-refactor-handoff.md'], ['md', 'README.md'], ['md', 'roadmap.md']],
        feed: [['12:20', 'Reviewer 补充归档建议'], ['11:54', 'README 入口整理完成'], ['11:36', 'roadmap 旧内容完成归档']]
      }
    };
    return data[chatId];
  }

  function stateClass(state) {
    return state === '运行中' ? 'thinking' : state === '已完成' ? 'ready' : 'queued';
  }

  function emptyState(kind, title, copy, action) {
    return `<article class="state-panel ${kind} embedded-state"><div class="state-mark" aria-hidden="true">${stateIcon(kind)}</div><h3>${escapeHtml(title)}</h3><p>${escapeHtml(copy)}</p><button type="button">${escapeHtml(action)}</button></article>`;
  }

  function stateIcon(kind) {
    const map = {
      empty: 'inbox',
      invalid: 'lock',
      missing: 'error404'
    };
    return navIcon(map[kind] || 'states');
  }

  function setInspectorMode(mode = 'overview') {
    inspector.querySelectorAll('[data-inspector-mode]').forEach(tab => {
      const active = tab.dataset.inspectorMode === mode;
      tab.classList.toggle('active', active);
      tab.setAttribute('aria-selected', String(active));
    });
  }

  function renderInspector(chatId) {
    if (isDirectMessage(chatId)) {
      renderPersonInspector(chatId);
      return;
    }
    const state = inspectorState[chatId] || inspectorState.orchestrator;
    setInspectorMode('overview');
    const body = inspector.querySelector('.insp-body');
    if (!body) return;
    body.innerHTML = `
      <div class="insp-panel active" data-panel="overview">
        <section class="monitor-section">
          ${monitorSectionHead(state.todoTitle)}
          <div class="monitor-list">
            ${state.tasks.map(([status, label]) => monitorTask(status, label)).join('')}
          </div>
        </section>
        <div class="section-divider"></div>
        <section class="monitor-section">
          ${monitorSectionHead('产物')}
          <div class="monitor-kicker">${escapeHtml(state.kicker)}</div>
          <div class="monitor-subhead">最终文件</div>
          ${inspectorFileRow(state.final[0], state.final[1], 'primary')}
          <div class="monitor-subhead">工作文件</div>
          <div class="monitor-file-list">
            ${state.files.map(([type, name]) => inspectorFileRow(type, name)).join('')}
          </div>
        </section>
      </div>
    `;
  }

  function renderPersonInspector(chatId) {
    const people = {
      johnny: {
        name: 'Johnny',
        initials: 'J',
        role: 'TokenDance · 维护者',
        status: '在线',
        color: 'linear-gradient(135deg, #2f8f73, #62b58b)',
        shared: [['md', 'AgentHub 设计评审.md'], ['xlsx', '项目排期.xlsx']],
        projects: ['AI 游戏项目', 'AgentHub Desktop']
      },
      trump: {
        name: 'Trump',
        initials: 'T',
        role: 'TokenDance · 协作者',
        status: '离线 · 10:18',
        color: 'linear-gradient(135deg, #8f6b2f, #d0a14d)',
        shared: [['md', '云文档交互建议.md'], ['md', 'IM 对齐清单.md']],
        projects: ['文档重构', 'Design System']
      }
    };
    const person = people[chatId];
    setInspectorMode('overview');
    inspector.querySelector('.insp-body').innerHTML = `
      <div class="person-panel">
        <div class="person-card">
          <div class="person-avatar" style="background:${person.color}">${escapeHtml(person.initials)}</div>
          <h3>${escapeHtml(person.name)}</h3>
          <p>${escapeHtml(person.role)}</p>
          <span>${escapeHtml(person.status)}</span>
        </div>
        <section class="monitor-section">
          ${monitorSectionHead('快捷操作')}
          <div class="person-actions">
            <button type="button">发起语音</button>
            <button type="button">添加到项目</button>
          </div>
        </section>
        <div class="section-divider"></div>
        <section class="monitor-section">
          ${monitorSectionHead('最近共享')}
          <div class="monitor-file-list">
            ${person.shared.map(([type, name]) => inspectorFileRow(type, name)).join('')}
          </div>
        </section>
        <div class="section-divider"></div>
        <section class="monitor-section">
          ${monitorSectionHead('共同项目')}
          <div class="person-projects">${person.projects.map(project => `<span>${escapeHtml(project)}</span>`).join('')}</div>
        </section>
      </div>
    `;
  }

  function monitorTask(status, label) {
    if (status === 'done') {
      return `<div class="monitor-task done"><span class="monitor-check">${checkIcon()}</span><span>${escapeHtml(label)}</span></div>`;
    }
    if (status === 'active') {
      return `<div class="monitor-task active"><span class="monitor-active-dot"><span></span></span><span>${escapeHtml(label)}</span></div>`;
    }
    return `<div class="monitor-task"><span class="monitor-todo-dot"></span><span>${escapeHtml(label)}</span></div>`;
  }

  function inspectorFileRow(type, name, extraClass = '') {
    const openClass = inspectorPreviewFile?.name === name ? ' is-open' : '';
    return `<button class="monitor-file ${extraClass}${openClass}" type="button" data-preview-file="${escapeHtml(name)}" data-preview-type="${escapeHtml(type)}" aria-label="打开 ${escapeHtml(name)} 只读预览">${fileIcon(type, name)}<span class="monitor-file-name">${escapeHtml(name)}</span><span class="monitor-file-action">${previewIcon()}</span></button>`;
  }

  function monitorSectionHead(title) {
    const safeTitle = escapeHtml(title);
    return `<div class="monitor-section-head"><span>${safeTitle}</span><button class="monitor-section-toggle" type="button" aria-expanded="true" aria-label="折叠 ${safeTitle}" title="折叠 ${safeTitle}">${chevronIcon()}</button></div>`;
  }

  function openInspectorFilePreview(name, type) {
    inspectorPreviewFile = { name, type };
    app.classList.remove('inspector-collapsed');
    app.classList.add('inspector-preview');
    setInspectorMode('files');
    inspector.querySelector('.insp-body').innerHTML = readonlyEditorPane(name, type);
    inspector.querySelector('.editor-code')?.focus({ preventScroll: true });
  }

  function closeInspectorFilePreview() {
    inspectorPreviewFile = null;
    app.classList.remove('inspector-preview');
    renderInspector(currentChatId);
  }

  function openInspectorBrowserPreview(url = DEMO_PREVIEW_URL) {
    inspectorPreviewFile = null;
    app.classList.remove('inspector-collapsed');
    app.classList.add('inspector-preview');
    setInspectorMode('browser');
    inspector.querySelector('.insp-body').innerHTML = browserPreviewPane(url);
  }

  function openInspectorDeployDetail() {
    inspectorPreviewFile = null;
    app.classList.remove('inspector-collapsed');
    app.classList.add('inspector-preview');
    setInspectorMode('files');
    inspector.querySelector('.insp-body').innerHTML = deployDetailPane();
  }

  function browserPreviewPane(url) {
    const headline = locale === 'en'
      ? 'Let agents work together on one desktop.'
      : '让 Agent 们在同一个桌面里协作。';
    const copy = locale === 'en'
      ? 'Chats, files, browser previews, and run state stay in one focused workspace.'
      : '聊天、文件、浏览器预览和运行状态集中在一个工作区。';
    const builder = locale === 'en' ? 'Drafts plan' : '生成方案';
    const reviewer = locale === 'en' ? 'Checks risk' : '复核风险';
    const deployer = locale === 'en' ? 'Prepares preview' : '准备预览';
    const activeAgents = locale === 'en' ? 'Agents active' : '活跃 Agent';
    const filesIndexed = locale === 'en' ? 'Files indexed' : '已索引文件';
    const staticPreview = locale === 'en' ? 'Static preview' : '静态预览';
    return `<section class="browser-preview-pane" aria-label="${escapeHtml(t('内置浏览器预览'))}">
      <div class="browser-toolbar">
        <button type="button" aria-label="${escapeHtml(t('后退'))}" title="${escapeHtml(t('后退'))}">${navIcon('back')}</button>
        <button type="button" aria-label="${escapeHtml(t('前进'))}" title="${escapeHtml(t('前进'))}">${navIcon('forward')}</button>
        <button type="button" aria-label="${escapeHtml(t('刷新'))}" title="${escapeHtml(t('刷新'))}" data-refresh-browser-preview>${navIcon('refresh')}</button>
        <div class="browser-address"><span>${navIcon('link')}</span><strong>${escapeHtml(url)}</strong></div>
        <button type="button" aria-label="${escapeHtml(t('关闭预览'))}" title="${escapeHtml(t('关闭预览'))}" data-close-file-preview>${closeIcon()}</button>
      </div>
      <div class="browser-frame-shell">
        <div class="browser-preview-page" role="document" aria-label="${escapeHtml(t('AgentHub Desktop 预览'))}">
          <header class="preview-page-topbar">
            <span class="preview-page-mark">AH</span>
            <strong>AgentHub Preview</strong>
            <span class="preview-page-status"><span></span>Ready</span>
          </header>
          <main class="preview-page-stage">
            <section class="preview-page-copy">
              <h4>${escapeHtml(headline)}</h4>
              <p>${escapeHtml(copy)}</p>
              <div class="preview-agent-list">
                <div><strong>Builder</strong><span>${escapeHtml(builder)}</span></div>
                <div><strong>Reviewer</strong><span>${escapeHtml(reviewer)}</span></div>
                <div><strong>Deployer</strong><span>${escapeHtml(deployer)}</span></div>
              </div>
            </section>
            <aside class="preview-page-metrics">
              <div><b>3</b><span>${escapeHtml(activeAgents)}</span></div>
              <div><b>12</b><span>${escapeHtml(filesIndexed)}</span></div>
              <div><b>Ready</b><span>${escapeHtml(staticPreview)}</span></div>
            </aside>
          </main>
        </div>
      </div>
      <div class="browser-status"><span>Desktop</span><span>Static mock</span><span>${escapeHtml(t('只读预览'))}</span></div>
    </section>`;
  }

  function deployDetailPane() {
    const files = [['html', 'desktop/index.html'], ['css', 'desktop/styles.css'], ['js', 'desktop/app.js']];
    return `<section class="deploy-detail-pane">
      <div class="deploy-detail-head">
        <span class="badge badge-success"><span class="dot"></span>已就绪</span>
        <strong>AgentHub Deploy · static</strong>
        <button class="editor-close" type="button" data-close-file-preview title="返回概览" aria-label="返回概览">${closeIcon()}</button>
      </div>
      <div class="deploy-detail-url"><span>${navIcon('link')}</span><strong>/agenthub-desktop/preview.html</strong></div>
      <section class="monitor-section">
        ${monitorSectionHead('工作文件')}
        <div class="monitor-file-list">${files.map(([type, name]) => inspectorFileRow(type, name)).join('')}</div>
      </section>
      <section class="monitor-section">
        ${monitorSectionHead('检查结果')}
        <div class="monitor-list">
          ${monitorTask('done', 'Vite 页面返回 200')}
          ${monitorTask('done', 'desktop 路由可访问')}
          ${monitorTask('active', '等待视觉验收确认')}
        </div>
      </section>
    </section>`;
  }

  function readonlyEditorPane(name, type) {
    const normalizedType = String(name).toLowerCase().match(/\.([a-z0-9]+)$/)?.[1] || type || 'file';
    const lines = filePreviewContent(name, normalizedType).split('\n');
    return `<section class="readonly-editor" aria-label="${escapeHtml(name)} 只读预览">
      <div class="editor-toolbar">
        <div class="editor-file-title">${fileIcon(normalizedType, name)}<div><strong>${escapeHtml(name)}</strong><span>只读 · ${escapeHtml(normalizedType.toUpperCase())}</span></div></div>
        <button class="editor-close" type="button" data-close-file-preview title="返回概览" aria-label="返回概览">${closeIcon()}</button>
      </div>
      <div class="editor-meta"><span>${escapeHtml(currentChatId)}</span><span>UTF-8</span><span>Read only</span><span>${lines.length} lines</span></div>
      <pre class="editor-code" tabindex="0"><code>${lines.map((line, index) => `<span><em>${index + 1}</em><b>${escapeHtml(line) || ' '}</b></span>`).join('')}</code></pre>
    </section>`;
  }

  function filePreviewContent(name, type) {
    const samples = {
      'sqlite-migration-plan.md': `# B0 SQLite 迁移方案

## 目标
- 新增 thread/message 索引，保持现有会话可回滚。
- 使用 FTS5 支持本地消息搜索。
- 迁移脚本必须可以重复执行并输出校验摘要。

## 顺序
1. 备份当前 SQLite 数据库。
2. 创建 chat_threads 与 message_search 虚表。
3. 回填历史消息索引。
4. 写入 migration_state 并生成校验报告。`,
      'migrations/0007_chat_threads.sql': `BEGIN;

CREATE TABLE IF NOT EXISTS chat_threads (
  id TEXT PRIMARY KEY,
  title TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE VIRTUAL TABLE IF NOT EXISTS message_search
USING fts5(thread_id, role, body, tokenize = 'unicode61');

COMMIT;`,
      'hooks/useThreadNavigation.ts': `export function useThreadNavigation() {
  const openThread = (threadId: string) => {
    window.dispatchEvent(new CustomEvent('agenthub:thread-open', {
      detail: { threadId }
    }));
  };

  return { openThread };
}`,
      'B0-SQLITE-RISKS.md': `# B0 SQLite 风险清单

- FTS5 在旧 SQLite 运行时可能不可用。
- 长会话回填需要分批，避免阻塞 UI。
- 回滚必须保留原始 message id 映射。
- 搜索索引损坏时应降级到普通 LIKE 查询。`,
      'AgentHub 设计评审.md': `# AgentHub 设计评审

## 结论
当前 Desktop demo 应以 IM 工作台为主，概览作为上下文侧栏。

## 待办
- 私聊、群聊、Agent 会话分型。
- 文件预览在右侧内联打开。
- 所有控件对齐 design-system-v3 token。`,
      '项目排期.xlsx': `Sheet: AgentHub Desktop

Task,Owner,Due,Status
私聊入口,Johnny,Today,Done
右栏文件预览,Builder,Today,In progress
设计系统对齐,Reviewer,Tomorrow,Review`,
      '云文档交互建议.md': `# 云文档交互建议

- 聊天内的云文档 tab 不跳全局页面。
- 列表使用轻量表格，不使用大卡片。
- 文件点击进入右侧只读预览。`,
      'IM 对齐清单.md': `# IM 对齐清单

- 最近消息按更新时间排序。
- 输入框显示发送对象。
- 真人私聊不显示模型标签。
- 项目群展示公告和项目 tab。`
    };
    if (samples[name]) return samples[name];
    if (type === 'css') return `.agenthub-panel {\n  background: var(--surface);\n  border: 1px solid var(--bdr);\n  border-radius: var(--r-md);\n}`;
    if (type === 'html') return `<section class="agenthub-demo">\n  <h1>AgentHub</h1>\n  <p>Read-only preview</p>\n</section>`;
    if (type === 'js') return `export function previewFile(path) {\n  return { path, readonly: true };\n}`;
    return `# ${name}\n\n该文件在 demo 中以只读预览方式打开。`;
  }

  function fileIcon(type, name = '') {
    const ext = String(name).toLowerCase().match(/\.([a-z0-9]+)$/)?.[1];
    const normalized = String(ext || type || 'file').toLowerCase().replace(/[^a-z0-9-]/g, '');
    return `<span class="file-icon ${escapeHtml(normalized)}" aria-hidden="true">${fileIconSvg(normalized)}</span>`;
  }

  function fileIconSvg(type) {
    const icons = {
      md: '<svg viewBox="0 0 24 24" fill="currentColor"><rect x="2.5" y="5" width="19" height="14" rx="1.6"/><path fill="var(--surface)" d="M5.2 15.5V8.6h2l1.75 2.2 1.75-2.2h2v6.9h-2v-4l-1.75 2.08L7.2 11.5v4h-2Zm10.7 0-2.5-3.05h1.65V8.6h1.9v3.85h1.65l-2.7 3.05Z"/></svg>',
      markdown: '<svg viewBox="0 0 24 24" fill="currentColor"><rect x="2.5" y="5" width="19" height="14" rx="1.6"/><path fill="var(--surface)" d="M5.2 15.5V8.6h2l1.75 2.2 1.75-2.2h2v6.9h-2v-4l-1.75 2.08L7.2 11.5v4h-2Zm10.7 0-2.5-3.05h1.65V8.6h1.9v3.85h1.65l-2.7 3.05Z"/></svg>',
      css: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M4 2h16l-1.45 16.25L12 22l-6.55-3.75L4 2Z"/><path fill="var(--surface)" d="M8.2 7h8l-.18 2H10.4l.13 1.55h5.35l-.42 4.75L12 17.3l-3.45-2-.22-2.48h2.05l.1 1.12L12 14.8l1.52-.86.13-1.45H8.15L7.8 7Z"/></svg>',
      html: '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M4 2h16l-1.45 16.25L12 22l-6.55-3.75L4 2Z"/><path fill="var(--surface)" d="M8.05 7h7.9l-.18 2H10.2l.13 1.45h5.3l-.42 4.85L12 17.25l-3.2-1.95-.22-2.45h2.02l.1 1.1 1.3.78 1.32-.78.14-1.55H8.46L8.05 7Z"/></svg>',
      js: '<svg viewBox="0 0 24 24" fill="currentColor"><rect x="3" y="3" width="18" height="18" rx="2"/><path fill="var(--surface)" d="M8.3 16.1c.35.55.78.95 1.55.95.72 0 1.15-.36 1.15-1.75V8.2h1.95v7.15c0 2.05-1.2 3.25-3.02 3.25-1.62 0-2.56-.84-3.04-1.85l1.41-.65Zm5.8-.16c.52.85 1.2 1.18 2.05 1.18.86 0 1.4-.42 1.4-1 0-.7-.55-.95-1.5-1.36l-.52-.22c-1.48-.63-2.46-1.42-2.46-3.1 0-1.54 1.17-2.7 3-2.7 1.3 0 2.24.45 2.91 1.64l-1.38.88c-.35-.63-.72-.88-1.53-.88-.7 0-1.15.44-1.15.98 0 .68.42.95 1.38 1.37l.52.22c1.75.75 2.73 1.52 2.73 3.24 0 1.86-1.46 2.88-3.42 2.88-1.92 0-3.16-.92-3.76-2.12l1.73-1Z"/></svg>',
      ts: '<svg viewBox="0 0 24 24" fill="currentColor"><rect x="3" y="3" width="18" height="18" rx="2"/><path fill="var(--surface)" d="M6.4 9.1h7.1v1.82h-2.55v7.18H8.96v-7.18H6.4V9.1Zm7.55 7.72c.48.76 1.1 1.05 1.86 1.05.78 0 1.26-.36 1.26-.9 0-.62-.5-.84-1.35-1.2l-.48-.2c-1.35-.58-2.23-1.28-2.23-2.78 0-1.4 1.06-2.46 2.72-2.46 1.2 0 2.04.42 2.66 1.48l-1.26.8c-.32-.56-.66-.78-1.4-.78-.64 0-1.04.4-1.04.9 0 .6.38.84 1.25 1.22l.48.2c1.58.68 2.47 1.36 2.47 2.92 0 1.68-1.32 2.6-3.1 2.6-1.72 0-2.84-.82-3.4-1.9l1.56-.95Z"/></svg>',
      sql: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><ellipse cx="12" cy="5.5" rx="7" ry="3"/><path d="M5 5.5v8.8c0 1.65 3.13 3 7 3s7-1.35 7-3V5.5"/><path d="M5 10c0 1.65 3.13 3 7 3s7-1.35 7-3"/></svg>',
      db: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><ellipse cx="12" cy="5.5" rx="7" ry="3"/><path d="M5 5.5v13c0 1.65 3.13 3 7 3s7-1.35 7-3v-13"/><path d="M5 12c0 1.65 3.13 3 7 3s7-1.35 7-3"/></svg>',
      yaml: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9"><path d="M8 8 4 12l4 4M16 8l4 4-4 4"/><path d="m13.5 6-3 12"/></svg>',
      yml: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9"><path d="M8 8 4 12l4 4M16 8l4 4-4 4"/><path d="m13.5 6-3 12"/></svg>',
      ps1: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9"><path d="m5 7 5 5-5 5"/><path d="M12 17h7"/></svg>',
      powershell: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9"><path d="m5 7 5 5-5 5"/><path d="M12 17h7"/></svg>',
      git: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M7 7a2 2 0 1 0 0 .01V17a2 2 0 1 0 2 2"/><path d="M7 9c4 0 4 3 8 3"/><circle cx="17" cy="12" r="2"/></svg>',
      xlsx: '<svg viewBox="0 0 24 24" fill="currentColor"><rect x="3" y="3" width="18" height="18" rx="2"/><path fill="var(--surface)" d="M7 8.2h2.25l1.48 2.62 1.5-2.62h2.1l-2.45 4.04 2.68 4.56h-2.24l-1.68-2.98-1.72 2.98H6.8l2.72-4.48L7 8.2Zm8.2.05h2v8.5h-2v-8.5Z"/></svg>',
      link: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9"><path d="M14 3h7v7"/><path d="M10 14 21 3"/><path d="M19 14v5a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h5"/></svg>'
    };
    return icons[type] || '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M14 2H7a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V7z"/><path d="M14 2v5h5"/></svg>';
  }

  function checkIcon() {
    return '<svg viewBox="0 0 24 24" fill="currentColor"><path d="M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20Zm-1.2 13.8-4-4 1.4-1.4 2.6 2.6 5.9-5.9 1.4 1.4-7.3 7.3Z"/></svg>';
  }

  function chevronIcon() {
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><polyline points="6 9 12 15 18 9"/></svg>';
  }

  function closeIcon() {
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M6 6l12 12M18 6 6 18"/></svg>';
  }

  function previewIcon() {
    return '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M9 18H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h10a2 2 0 0 1 2 2v3"/><path d="M9 8h5"/><path d="M9 12h3"/><path d="M14 15h6"/><path d="m17 12 3 3-3 3"/></svg>';
  }

  function navGlyph(name) {
    return `<span class="nav-glyph">${navIcon(name)}</span>`;
  }

  function navIcon(name) {
    const icons = {
      users: '<svg viewBox="0 0 24 24"><path d="M16 21v-2a4 4 0 0 0-4-4H7a4 4 0 0 0-4 4v2"/><circle cx="9.5" cy="7" r="3.5"/><path d="M20.5 21v-2.2a3.4 3.4 0 0 0-2.4-3.2"/><path d="M16.4 3.5a3.4 3.4 0 0 1 0 6.6"/></svg>',
      user: '<svg viewBox="0 0 24 24"><circle cx="12" cy="8" r="4"/><path d="M5 21v-1a7 7 0 0 1 14 0v1"/></svg>',
      external: '<svg viewBox="0 0 24 24"><path d="M8 18a6 6 0 0 1 8-8"/><path d="M10 14a6 6 0 0 1 8-8"/><path d="M14 19h5v-5"/><path d="m19 19-6-6"/></svg>',
      userPlus: '<svg viewBox="0 0 24 24"><circle cx="9" cy="7" r="3.5"/><path d="M3 21v-1.5A4.5 4.5 0 0 1 7.5 15h3"/><path d="M17 11v8"/><path d="M13 15h8"/></svg>',
      star: '<svg viewBox="0 0 24 24"><path d="m12 3 2.7 5.5 6.1.9-4.4 4.3 1 6-5.4-2.9-5.4 2.9 1-6-4.4-4.3 6.1-.9Z"/></svg>',
      groups: '<svg viewBox="0 0 24 24"><path d="M4 7.5A2.5 2.5 0 0 1 6.5 5h11A2.5 2.5 0 0 1 20 7.5v9A2.5 2.5 0 0 1 17.5 19h-11A2.5 2.5 0 0 1 4 16.5Z"/><path d="M8 9h8"/><path d="M8 13h5"/></svg>',
      service: '<svg viewBox="0 0 24 24"><path d="M4 13a8 8 0 0 1 16 0"/><path d="M5 13h3v5H6a2 2 0 0 1-2-2v-1a2 2 0 0 1 2-2Z"/><path d="M16 13h3a2 2 0 0 1 2 2v1a2 2 0 0 1-2 2h-2v-5Z"/><path d="M17 18c0 2-1.8 3-5 3"/></svg>',
      help: '<svg viewBox="0 0 24 24"><circle cx="12" cy="12" r="9"/><path d="M9.5 9a2.8 2.8 0 0 1 5.1 1.6c0 1.9-2.6 2.2-2.6 4"/><path d="M12 18h.01"/></svg>',
      home: '<svg viewBox="0 0 24 24"><path d="m4 11 8-7 8 7"/><path d="M6 10v10h12V10"/><path d="M10 20v-5h4v5"/></svg>',
      drive: '<svg viewBox="0 0 24 24"><path d="M4 17h16"/><path d="m7 17 3-10h4l3 10"/><path d="M7 17l-2 4h14l-2-4"/></svg>',
      library: '<svg viewBox="0 0 24 24"><path d="M5 4h5v17H5z"/><path d="M10 4h5v17h-5z"/><path d="m17 5 3 16"/></svg>',
      notes: '<svg viewBox="0 0 24 24"><path d="M6 4h12v16H6z"/><path d="M9 8h6"/><path d="M9 12h6"/><path d="M9 16h4"/></svg>',
      download: '<svg viewBox="0 0 24 24"><path d="M12 4v10"/><path d="m8 10 4 4 4-4"/><path d="M5 20h14"/></svg>',
      package: '<svg viewBox="0 0 24 24"><path d="m12 3 8 4.5v9L12 21l-8-4.5v-9Z"/><path d="M4 7.5 12 12l8-4.5"/><path d="M12 12v9"/></svg>',
      store: '<svg viewBox="0 0 24 24"><path d="M4 10h16l-1.5-6h-13Z"/><path d="M6 10v10h12V10"/><path d="M9 20v-5h6v5"/></svg>',
      policy: '<svg viewBox="0 0 24 24"><path d="M12 3v5l3-3"/><path d="M12 8 9 5"/><path d="M5 12a7 7 0 0 1 13-3"/><path d="M12 21v-5l-3 3"/><path d="m12 16 3 3"/><path d="M19 12a7 7 0 0 1-13 3"/></svg>',
      tools: '<svg viewBox="0 0 24 24"><path d="m14.7 6.3 3 3"/><path d="M4 20l7.5-7.5"/><path d="M13 5a4 4 0 0 0 5 5l-8 8H6v-4Z"/></svg>',
      model: '<svg viewBox="0 0 24 24"><rect x="5" y="5" width="14" height="14" rx="2"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/><path d="M9 9h6v6H9z"/></svg>',
      audit: '<svg viewBox="0 0 24 24"><path d="M6 4h12v18H6z"/><path d="M9 8h6"/><path d="M9 12h6"/><path d="M9 16h3"/><path d="m15 17 1.5 1.5 3-3"/></svg>',
      folder: '<svg viewBox="0 0 24 24"><path d="M4 6h7l2 2h7v12H4z"/></svg>',
      grid: '<svg viewBox="0 0 24 24"><path d="M5 5h6v6H5z"/><path d="M13 5h6v6h-6z"/><path d="M5 13h6v6H5z"/><path d="M13 13h6v6h-6z"/></svg>',
      running: '<svg viewBox="0 0 24 24"><path d="M5 12h6"/><path d="m12 5 7 7-7 7"/></svg>',
      done: '<svg viewBox="0 0 24 24"><path d="M20 6 9 17l-5-5"/></svg>',
      archive: '<svg viewBox="0 0 24 24"><path d="M4 7h16"/><path d="M6 7v14h12V7"/><path d="M9 11h6"/><path d="M5 3h14v4H5z"/></svg>',
      palette: '<svg viewBox="0 0 24 24"><path d="M12 4a8 8 0 0 0 0 16h1.5a1.8 1.8 0 0 0 .6-3.5 1.8 1.8 0 0 1 .6-3.5H16a4 4 0 0 0 0-8Z"/><circle cx="8.5" cy="10" r=".8"/><circle cx="11" cy="8" r=".8"/><circle cx="7.5" cy="13.5" r=".8"/></svg>',
      bell: '<svg viewBox="0 0 24 24"><path d="M6 9a6 6 0 0 1 12 0c0 7 2 7 2 9H4c0-2 2-2 2-9"/><path d="M10 21h4"/></svg>',
      agent: '<svg viewBox="0 0 24 24"><rect x="4" y="9" width="16" height="11" rx="2"/><path d="M12 5v4"/><circle cx="12" cy="4" r="2"/><path d="M8 14h.1M16 14h.1"/></svg>',
      laptop: '<svg viewBox="0 0 24 24"><path d="M5 5h14v10H5z"/><path d="M3 19h18l-2-4H5Z"/></svg>',
      states: '<svg viewBox="0 0 24 24"><path d="M5 7h14"/><path d="M5 12h14"/><path d="M5 17h14"/><circle cx="7" cy="7" r="2"/><circle cx="12" cy="12" r="2"/><circle cx="17" cy="17" r="2"/></svg>',
      inbox: '<svg viewBox="0 0 24 24"><path d="M4 13h4l2 3h4l2-3h4"/><path d="M5 13 7.5 5h9L19 13v6H5Z"/></svg>',
      lock: '<svg viewBox="0 0 24 24"><rect x="5" y="10" width="14" height="10" rx="2"/><path d="M8 10V8a4 4 0 0 1 8 0v2"/><path d="M12 14v2"/></svg>',
      error404: '<svg viewBox="0 0 24 24"><path d="M14 3H6v18h12V7Z"/><path d="M14 3v4h4"/><path d="M9.5 12.5h.01"/><path d="M14.5 12.5h.01"/><path d="M10 17c1.2-1 2.8-1 4 0"/></svg>',
      settings: '<svg viewBox="0 0 24 24"><path d="M12 8a4 4 0 1 0 0 8a4 4 0 0 0 0-8Z"/><path d="M4 12h2m12 0h2M12 4v2m0 12v2M6.3 6.3l1.4 1.4m8.6 8.6l1.4 1.4m0-11.4l-1.4 1.4m-8.6 8.6l-1.4 1.4"/></svg>',
      copy: '<svg viewBox="0 0 24 24"><rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/></svg>',
      logout: '<svg viewBox="0 0 24 24"><path d="M10 5H6a2 2 0 0 0-2 2v10a2 2 0 0 0 2 2h4"/><path d="M14 8l4 4-4 4"/><path d="M18 12H9"/></svg>',
      qrcode: '<svg viewBox="0 0 24 24"><path d="M4 4h6v6H4z"/><path d="M14 4h6v6h-6z"/><path d="M4 14h6v6H4z"/><path d="M14 14h2v2h-2z"/><path d="M18 14h2v4h-4v2h-2v-4h4z"/></svg>',
      check: '<svg viewBox="0 0 24 24"><path d="M20 6 9 17l-5-5"/></svg>',
      plus: '<svg viewBox="0 0 24 24"><path d="M12 5v14"/><path d="M5 12h14"/></svg>',
      upload: '<svg viewBox="0 0 24 24"><path d="M12 20V6"/><path d="m7 11 5-5 5 5"/><path d="M5 20h14"/></svg>',
      template: '<svg viewBox="0 0 24 24"><path d="M5 5h6v6H5z"/><path d="M13 5h6v6h-6z"/><path d="M5 13h14v6H5z"/></svg>',
      fileText: '<svg viewBox="0 0 24 24"><path d="M14 3H6v18h12V7Z"/><path d="M14 3v4h4"/><path d="M9 12h6"/><path d="M9 16h4"/></svg>',
      filter: '<svg viewBox="0 0 24 24"><path d="M4 6h16"/><path d="M7 12h10"/><path d="M10 18h4"/></svg>',
      back: '<svg viewBox="0 0 24 24"><path d="M15 18 9 12l6-6"/><path d="M20 12H9"/></svg>',
      forward: '<svg viewBox="0 0 24 24"><path d="m9 18 6-6-6-6"/><path d="M4 12h11"/></svg>',
      refresh: '<svg viewBox="0 0 24 24"><path d="M20 11a8 8 0 0 0-14.5-4.6L4 8"/><path d="M4 4v4h4"/><path d="M4 13a8 8 0 0 0 14.5 4.6L20 16"/><path d="M20 20v-4h-4"/></svg>',
      more: '<svg viewBox="0 0 24 24"><circle cx="5" cy="12" r="1.5"/><circle cx="12" cy="12" r="1.5"/><circle cx="19" cy="12" r="1.5"/></svg>'
    };
    return icons[name] || icons.folder;
  }

  function renderWorkbench(page, pane) {
    app.classList.remove('is-chat');
    app.classList.add('is-workbench');
    main.classList.add('workbench-mode');
    const views = {
      contacts: contactsView,
      docs: docsView,
      agents: agentsView,
      runs: runsView,
      projects: projectsView,
      settings: settingsView
    };
    try {
      main.innerHTML = views[page] ? views[page](pane) : routeMissingView(page);
    } catch (error) {
      console.error('[AgentHub demo] failed to render route', page, error);
      main.innerHTML = routeErrorView(page, error);
    }
    safeUiCleanup();
    refreshSelectableCards();
    applyLocale();
  }

  function routeMissingView(page) {
    return `<section class="workbench"><main class="workbench-main">${emptyState('missing', '路由未配置', `${escapeHtml(page || 'unknown')} 没有绑定页面视图。`, '返回消息')}</main></section>`;
  }

  function routeErrorView(page, error) {
    const message = error?.message || String(error || 'unknown error');
    return `<section class="workbench"><main class="workbench-main">${emptyState('invalid', '页面渲染失败', `${escapeHtml(page || 'unknown')}: ${escapeHtml(message)}`, '查看控制台')}</main></section>`;
  }

  function navigateRail(page) {
    const target = page || 'chat';
    setActiveRail(target);
    if (target === 'chat') {
      const activeChat = document.querySelector('.sidebar-item.active')?.dataset.chat || currentChatId || 'builder';
      renderChat(activeChat, currentChatPane);
      safeUiCleanup();
      return;
    }
    if (target === 'agents') currentAgentPane = 'installed';
    if (target === 'runs') currentRunPane = 'owned';
    renderWorkbench(target);
  }

  function safeUiCleanup() {
    try { closeProfilePopover(); } catch (_) {}
    try { closeCardContextMenu(); } catch (_) {}
    try { clearSelection(); } catch (_) {}
  }

  function contactsView(pane = 'internal') {
    const nav = [
      ['internal', '组织内联系人', 'users'],
      ['external', '外部联系人', 'external'],
      ['new', '新的联系人', 'userPlus'],
      ['starred', '星标联系人', 'star'],
      ['groups', '我的群组', 'groups'],
      ['service', '服务台', 'service']
    ];
    return `<section class="workbench contacts-page"><aside class="workbench-nav"><div class="workbench-title">通讯录</div><input class="workbench-search" placeholder="搜索联系人、群组或服务台" aria-label="搜索联系人、群组或服务台"><div class="org-row"><div class="org-logo">TD</div><span>TokenDance</span><button>管理</button></div>${nav.map(([id,label,icon])=>`<button class="nav-row ${pane===id?'active':''}" type="button" data-contact-pane="${id}">${navGlyph(icon)}${label}${id==='new'?'<small>2</small>':''}</button>`).join('')}<div class="nav-caption">最近联系人</div>${['Johnny','Trump','AgentHub 设计评审','文档重构'].map(name=>`<div class="doc-shortcut">${escapeHtml(name)}</div>`).join('')}</aside>${contactsMainView(pane)}</section>`;
  }

  function contactsMainView(pane = 'internal') {
    const people = [
      ['Demo User', 'D', '当前用户', 'TokenDance', '在线'],
      ['Johnny', 'J', '维护者', 'AgentHub Desktop', '刚刚活跃'],
      ['Trump', 'T', '协作者', '设计评审', '今天 10:18']
    ];
    const external = [
      ['Alex Chen', 'A', '外部 PM', 'VectorControl 合作方', '待同步项目权限'],
      ['Mira Lee', 'M', '设计顾问', 'UI Review', '可发起对话']
    ];
    const pending = [
      ['Nora Wang', 'N', '申请加入 TokenDance', '手机号邀请', '待确认'],
      ['Leo Xu', 'L', '外部联系人请求', '企业链接', '待备注']
    ];
    const groups = [
      ['AgentHub 设计评审', 'A', '8 人', '最近消息：云文档页需要收紧表格密度'],
      ['AI 游戏项目', 'P', '5 人', '最近消息：题材方向研究进行中'],
      ['文档重构', 'W', '3 人', '最近消息：等待归档确认']
    ];
    const service = [
      ['账号与权限', 'S', 'TokenDance ID / 企业成员 / 外部联系人权限'],
      ['Agent 运行支持', 'A', '项目运行卡住、工具权限、模型配置'],
      ['云文档支持', 'D', '文档分享、归档、知识库权限']
    ];

    if (pane === 'external') {
      return contactsListPage('外部联系人', '客户、合作方和临时项目协作者，不进入 TokenDance 组织架构。', '添加外部联系人', external);
    }
    if (pane === 'new') {
      return `<main class="workbench-main contacts-main"><div class="workbench-head"><div><h1>新的联系人</h1><p class="head-subcopy">处理企业成员申请、外部联系人请求和手机号邀请。</p></div><button class="outline-action contact-add-btn" type="button" data-open-add-contact>添加联系人</button></div><div class="contact-quick-grid"><button type="button" data-open-add-contact><span>邀请企业成员</span><strong>生成二维码、链接、邀请码或手机号邀请。</strong></button><button type="button" data-open-add-contact><span>添加外部联系人</span><strong>适合客户、合作方和临时项目协作者。</strong></button></div><div class="member-section-title">待处理</div><div class="member-list">${pending.map(contactRow).join('')}</div></main>`;
    }
    if (pane === 'starred') {
      return contactsListPage('星标联系人', '常用联系人会固定在这里，便于快速发起对话和项目协作。', '管理星标', [people[1], people[2]]);
    }
    if (pane === 'groups') {
      return `<main class="workbench-main contacts-main"><div class="workbench-head"><div><h1>我的群组</h1><p class="head-subcopy">项目群、评审群和协作群统一管理，按最新消息排序。</p></div><button class="outline-action contact-add-btn" type="button">创建群组</button></div><div class="member-section-title">TokenDance 群组</div><div class="member-list">${groups.map(groupRow).join('')}</div></main>`;
    }
    if (pane === 'service') {
      return `<main class="workbench-main contacts-main"><div class="workbench-head"><div><h1>服务台</h1><p class="head-subcopy">把账号、Agent 运行和云文档问题转给对应支持入口。</p></div><button class="outline-action contact-add-btn" type="button">新建工单</button></div><div class="contact-service-grid">${service.map(([name, initials, desc])=>`<button class="service-card" type="button"><div class="member-av">${escapeHtml(initials)}</div><div><strong>${escapeHtml(name)}</strong><span>${escapeHtml(desc)}</span></div><em>进入</em></button>`).join('')}</div></main>`;
    }
    return contactsListPage('组织内联系人', 'TokenDance 成员和外部联系人统一从这里添加、确认和发起对话。', '添加联系人', people, true);
  }

  function contactsListPage(title, copy, action, rows, showQuick = false) {
    return `<main class="workbench-main contacts-main"><div class="workbench-head"><div><h1>${escapeHtml(title)}</h1><p class="head-subcopy">${escapeHtml(copy)}</p></div><button class="outline-action contact-add-btn" type="button" data-open-add-contact>${escapeHtml(action)}</button></div>${showQuick ? `<div class="contact-quick-grid"><button type="button" data-open-add-contact><span>企业成员</span><strong>通过二维码、链接或手机号邀请同事加入 TokenDance</strong></button><button type="button" data-open-add-contact><span>外部联系人</span><strong>添加客户、合作方或临时协作者到通讯录</strong></button></div>` : ''}<div class="member-section-title">${title === '外部联系人' ? '外部联系人' : 'TokenDance'}</div><div class="member-list">${rows.map(contactRow).join('')}</div></main>`;
  }

  function contactRow([name, initials, tag, org, status]) {
    return `<button class="member-row" type="button"><div class="member-av" ${profileAttrs(profileIdForName(name))}>${escapeHtml(initials)}</div><span class="member-name">${escapeHtml(name)}</span>${tag?`<span class="member-tag">${escapeHtml(tag)}</span>`:''}<span class="member-org">${escapeHtml(org)}</span><span class="member-status">${escapeHtml(status)}</span></button>`;
  }

  function groupRow([name, initials, count, latest]) {
    return `<button class="member-row group-member-row" type="button"><div class="member-av" ${profileAttrs(profileIdForName(name))}>${escapeHtml(initials)}</div><span class="member-name">${escapeHtml(name)}</span><span class="member-tag">${escapeHtml(count)}</span><span class="member-org">${escapeHtml(latest)}</span><span class="member-status">打开群聊</span></button>`;
  }

  function addContactModal() {
    return `<div class="modal-backdrop" data-close-modal>
      <section class="contact-modal" role="dialog" aria-modal="true" aria-labelledby="addContactTitle">
        <button class="modal-close" type="button" data-close-modal aria-label="关闭">${closeIcon()}</button>
        <div class="modal-head">
          <h2 id="addContactTitle">添加联系人</h2>
          <p>邀请企业成员加入 TokenDance，或添加外部联系人用于项目协作。</p>
        </div>
        <div class="contact-modal-tabs" role="tablist">
          <button class="active" type="button" data-contact-tab="qr">企业二维码</button>
          <button type="button" data-contact-tab="link">企业链接</button>
          <button type="button" data-contact-tab="code">企业邀请码</button>
          <button type="button" data-contact-tab="phone">手机号</button>
        </div>
        <div class="contact-modal-body" data-contact-panel>
          ${contactInvitePanel('qr')}
        </div>
      </section>
    </div>`;
  }

  function contactInvitePanel(type) {
    if (type === 'link') {
      return `<div class="invite-link-panel"><label>邀请链接</label><div class="invite-copy-row"><input readonly value="https://agenthub.example.invalid/invite/TD-2026" aria-label="邀请链接"><button type="button" data-copy-invite>复制链接</button></div><p>适合发给已在 TokenDance 协作空间内的同事。</p></div>`;
    }
    if (type === 'code') {
      return `<div class="invite-code-panel"><span>TD-86K2-2026</span><p>企业邀请码 24 小时内有效，可通过 IM 或邮件发送。</p><button type="button" data-copy-invite>复制邀请码</button></div>`;
    }
    if (type === 'phone') {
      return `<form class="invite-phone-panel"><label>手机号</label><div class="invite-phone-row"><select aria-label="手机号区号"><option>+86</option><option>+852</option><option>+1</option></select><input placeholder="输入手机号" aria-label="手机号"></div><label>备注</label><input placeholder="例如：合作方 PM / 新同事" aria-label="邀请备注"><button type="button">发送邀请</button></form>`;
    }
    return `<div class="invite-qr-panel"><div class="qr-card"><div class="qr-grid" aria-label="企业二维码">${Array.from({ length: 81 }, (_, i) => `<span class="${(i * 7 + i) % 5 < 2 ? 'on' : ''}"></span>`).join('')}<b>TD</b></div></div><h3>TokenDance 企业二维码</h3><p>对方扫码后可申请加入企业，管理员确认后出现在组织内联系人。</p><div class="invite-expire">有效期至 2026年7月18日</div></div>`;
  }

  function docsView() {
    const rows = [
      ['AgentHub Desktop 设计系统对齐清单', '内部', '我的文档库', 'Demo User', '今天 14:52'],
      ['智能纪要：【AgentHub 设计评审】', '共享', '与我共享', 'Johnny', '今天 11:08'],
      ['SESSION-HANDOFF-2026-06-05.md', '', '项目产物', 'Codex', '昨天 22:40'],
      ['AgentHub IM 交互拆解', '内部', '我的文档库', 'Demo User', '6月4日 15:18'],
      ['TokenDance Design Contract v3', '共享', '知识库', 'Johnny', '6月3日 18:33'],
      ['AgentHub 开源项目深度研究', '外部', '我的文档库', 'Trump', '6月2日 19:42']
    ];
    const nav = [['主页', 'home'], ['云盘', 'drive'], ['知识库', 'library'], ['智能纪要', 'notes'], ['离线', 'download']];
    return `<section class="workbench docs-page"><aside class="workbench-nav"><div class="workbench-title">云文档</div><input class="workbench-search" placeholder="搜索" aria-label="搜索云文档">${nav.map(([x,icon],i)=>`<button class="nav-row ${i===0?'active':''}">${navGlyph(icon)}${x}${i===4?'<small>下载中...</small>':''}</button>`).join('')}<div class="nav-caption">我的文档库</div>${['NewAPI注册和导入CC-switch','知识问答','AgentHub 设计评审','白盒方向调研报告'].map(x=>`<div class="doc-shortcut">${x}</div>`).join('')}</aside><main class="workbench-main"><div class="workbench-head"><h1>主页</h1><button class="icon-action" type="button" aria-label="云文档设置">${navIcon('settings')}</button></div><div class="doc-actions"><button><span class="doc-action-icon blue">${navIcon('plus')}</span>新建</button><button><span class="doc-action-icon orange">${navIcon('upload')}</span>上传</button><button><span class="doc-action-icon multi">${navIcon('template')}</span>模板库</button></div><div class="doc-tabs"><span class="active">最近访问</span><span>归我所有</span><span>与我共享</span><span>收藏</span><span>${navIcon('plus')}</span></div><div class="doc-table"><div class="doc-table-head"><span>标题</span><span>位置</span><span>所有者</span><span>创建时间</span><span></span></div>${rows.map(([title,tag,place,owner,time])=>`<div class="doc-row"><span class="doc-title"><span class="doc-type">${navIcon('fileText')}</span>${title}${tag?`<em>${tag}</em>`:''}</span><span>${place}</span><span>${owner}</span><span>${time}</span><span class="doc-more">${navIcon('more')}</span></div>`).join('')}</div></main></section>`;
  }

  function runsView(pane = currentRunPane) {
    const nav = [['owned', '我负责的', 'users'], ['watching', '我关注的', 'star'], ['activity', '动态', 'running']];
    const quick = [['all', '全部任务'], ['created', '我创建的'], ['assigned', '我分配的'], ['done', '已完成']];
    const tasks = taskDirectory(pane);
    return `<section class="workbench tasks-page">
      <aside class="workbench-nav task-nav">
        <div class="workbench-title">任务</div>
        <button class="task-nav-more" type="button" aria-label="任务更多操作">${navIcon('more')}</button>
        ${nav.map(([id,label,icon])=>`<button class="nav-row ${pane===id?'active':''}" type="button" data-run-pane="${id}">${navGlyph(icon)}${label}${id==='owned'?'<small>3</small>':''}</button>`).join('')}
        <div class="nav-divider"></div>
        <div class="nav-caption">快速访问</div>
        ${quick.map(([id,label])=>`<button class="nav-row slim ${pane===id?'active-soft':''}" type="button" data-run-pane="${id}">${navGlyph(id==='done'?'done':'folder')}${label}</button>`).join('')}
        <div class="nav-divider"></div>
        <button class="nav-row slim" type="button">${navGlyph('fileText')}任务清单<small>+</small></button>
        <button class="nav-row slim" type="button">${navGlyph('plus')}新建分组</button>
      </aside>
      <main class="workbench-main task-main">
        <div class="task-head">
          <div><h1>${taskPaneTitle(pane)}</h1><p class="head-subcopy">跨项目任务中心；项目页只展示当前项目内任务和运行。</p></div>
          <div class="task-head-actions"><button class="btn btn-p" type="button">新建任务</button><button class="icon-action" type="button" aria-label="切换视图">${navIcon('grid')}</button></div>
        </div>
        <div class="task-stats">
          ${taskStat('未完成', tasks.filter(task => task[6] !== '已完成').length)}
          ${taskStat('今天截止', tasks.filter(task => task[4].includes('今天')).length)}
          ${taskStat('跨项目', new Set(tasks.map(task => task[1])).size)}
        </div>
        <div class="task-view-tabs"><button class="active" type="button">列表</button><button type="button">看板</button><button type="button">仪表盘</button></div>
        <div class="task-toolbar"><button type="button">${navIcon('plus')}新建任务</button><button class="active" type="button">${navIcon('filter')}筛选 1</button><button type="button">排序：拖拽自定义</button><button type="button">分组：自定义分组</button><button type="button">字段配置</button></div>
        ${taskTable(tasks)}
      </main>
    </section>`;
  }

  function taskStat(label, value) {
    return `<article class="task-stat"><span>${escapeHtml(label)}</span><strong>${escapeHtml(value)}</strong></article>`;
  }

  function taskDirectory(pane) {
    const all = [
      ['B0 SQLite 迁移方案', '前端重构任务', 'Builder', '今天 14:49', '明天 18:00', 'Demo User', '进行中'],
      ['云文档内嵌子页对齐', 'AgentHub 设计评审', 'Johnny', '今天 11:32', '今天 22:00', 'Demo User', '待评审'],
      ['项目公告收敛成群公告', '文档重构', 'Reviewer', '昨天 12:20', '6月8日', 'Trump', '待确认'],
      ['Agent 市场卡片完善', 'Agent 配置', 'Builder', '6月6日', '6月9日', 'Johnny', '未开始']
    ];
    if (pane === 'watching') return [all[1], all[2]];
    if (pane === 'activity') return [all[0], all[2], all[3]];
    if (pane === 'done') return [['README 结构更新', '文档重构', 'Builder', '6月2日', '6月2日', 'Johnny', '已完成']];
    return all;
  }

  function taskPaneTitle(pane) {
    return ({ owned: '我负责的', watching: '我关注的', activity: '动态', all: '全部任务', created: '我创建的', assigned: '我分配的', done: '已完成' }[pane] || '我负责的');
  }

  function taskTable(tasks) {
    return `<div class="task-table"><div class="task-table-head"><span>任务标题</span><span>所属项目</span><span>负责人</span><span>开始时间</span><span>截止时间</span><span>创建人</span></div><div class="task-group-title">${navIcon('running')}默认分组 <em>${tasks.length}</em></div>${tasks.map(([title, project, owner, start, due, creator, state])=>`<button class="task-row" type="button"><span class="task-name"><i class="${state==='已完成'?'done':state==='进行中'?'running':''}"></i>${escapeHtml(title)}<em>${escapeHtml(state)}</em></span><span>${escapeHtml(project)}</span><span>${escapeHtml(owner)}</span><span>${escapeHtml(start)}</span><span>${escapeHtml(due)}</span><span>${escapeHtml(creator)}</span></button>`).join('')}<button class="task-add-row" type="button">${navIcon('plus')}新建任务</button></div>`;
  }

  function agentsView(pane = 'installed') {
    const market = [
      ['Spec Writer', '把聊天结论整理成需求和验收标准', '文档', '适合需求澄清、PRD、验收标准'],
      ['Data Analyst', '读取表格和日志，生成趋势洞察', '数据', '适合运营报表、成本归因、日志分析'],
      ['Browser QA', '用浏览器截图检查页面和交互', '测试', '适合本地预览、视觉回归、可用性检查'],
      ['Release Captain', '发布检查、版本说明、回滚清单', '发布', '适合上线前检查、公告和回滚方案'],
      ['Security Reviewer', '审查权限边界、密钥暴露和风险项', '安全', '适合发布门禁、代码审计、风险登记'],
      ['Docs Librarian', '整理云文档、Handoff 和归档索引', '文档', '适合知识库、项目文档和长期归档']
    ];
    const nav = [
      ['installed', '已安装', 'package'],
      ['market', 'Agent 市场', 'store'],
      ['policy', '运行策略', 'policy'],
      ['tools', '工具权限', 'tools'],
      ['models', '模型配置', 'model'],
      ['audit', '审计日志', 'audit']
    ];
    const navHtml = nav.map(([id, label, icon]) => `<button class="nav-row ${pane === id ? 'active' : ''}" type="button" data-agent-pane="${id}">${navGlyph(icon)}${label}</button>`).join('');
    const paneViews = {
      installed: agentInstalledView,
      market: () => agentMarketView(market),
      policy: agentPolicyView,
      tools: agentToolsView,
      models: agentModelsView,
      audit: agentAuditView
    };
    const mainHtml = (paneViews[pane] || agentInstalledView)();
    return `<section class="workbench agents-page"><aside class="workbench-nav"><div class="workbench-title">Agent</div><input class="workbench-search" placeholder="搜索 Agent、模型或权限" aria-label="搜索 Agent、模型或权限"><div class="nav-caption">配置中心</div>${navHtml}<div class="nav-caption">最近变更</div>${['Builder 权限更新','Browser QA 已安装','DeepSeek-V4-Pro 路由'].map(item=>`<div class="doc-shortcut">${escapeHtml(item)}</div>`).join('')}</aside>${mainHtml}</section>`;
  }

  function agentInstalledView() {
    const selected = getSelectedAgent();
    const active = agentConfigs.filter(agent => agent.state === 'running' || agent.state === 'ready').length;
    const confirmCount = agentConfigs.reduce((total, agent) => total + Object.values(agent.tools).filter(value => value === '需确认').length, 0);
    return `<main class="workbench-main agent-main">
      <div class="workbench-head"><div><h1>Agent 配置</h1><p class="head-subcopy">编辑 Agent 基础配置、skills 和工具权限。当前为前端 demo 内存状态。</p></div><button class="outline-action" type="button" data-agent-add>${navIcon('plus')}添加 Agent</button></div>
      <div class="agent-summary-strip">
        ${agentStat('已安装', agentConfigs.length, 'active templates')}
        ${agentStat('可运行', active, 'running / ready')}
        ${agentStat('需确认权限', confirmCount, 'tool gates')}
        ${agentStat('默认模型', 'DeepSeek-V4-Pro', 'routing')}
      </div>
      <div class="agent-layout"><section class="agent-section"><div class="section-title-row"><h2>已安装 Agent</h2><span>${agentConfigs.length} active</span></div><div class="agent-config-list">${agentConfigs.map(agentConfigRow).join('')}</div></section>${agentEditPanel(selected)}</div>
    </main>`;
  }

  function agentStat(label, value, meta) {
    return `<article class="agent-stat"><span>${escapeHtml(label)}</span><strong>${escapeHtml(value)}</strong><small>${escapeHtml(meta)}</small></article>`;
  }

  function agentPolicyView() {
    const policies = [
      ['写入工作区文件', '中风险', '需要确认', 'Write File / apply_patch / 格式化输出'],
      ['执行 Shell 命令', '中风险', '需要确认', '构建、预览、轻量诊断允许进入确认队列'],
      ['访问浏览器截图', '低风险', '默认允许', '仅用于本地 demo 视觉检查和 DOM 验证'],
      ['生产部署动作', '高风险', '禁止', '当前 demo 不连接真实部署面']
    ];
    return `<main class="workbench-main agent-main"><div class="workbench-head"><div><h1>运行策略</h1><p class="head-subcopy">配置 Agent 执行边界、审批默认值和风险分级。这里展示前端 demo 的策略矩阵。</p></div><button class="outline-action" type="button">${navIcon('plus')}新增策略</button></div><div class="agent-policy-layout"><section class="agent-section"><div class="section-title-row"><h2>策略矩阵</h2><span>${policies.length} rules</span></div><div class="agent-rule-list">${policies.map(([name, level, action, desc]) => `<button class="agent-rule-row" type="button"><span class="rule-icon">${navIcon(level === '高风险' ? 'policy' : 'tools')}</span><div><strong>${escapeHtml(name)}</strong><small>${escapeHtml(desc)}</small></div><em class="${level === '高风险' ? 'risk-high' : level === '低风险' ? 'risk-low' : 'risk-mid'}">${escapeHtml(level)}</em><b>${escapeHtml(action)}</b></button>`).join('')}</div></section><section class="agent-section policy-side"><div class="section-title-row"><h2>默认审批流</h2><span>demo</span></div>${['只读动作自动通过', '写入动作进入用户确认', '高风险动作默认禁止', '每次运行记录审计事件'].map((item, index) => `<label class="policy-check"><input type="checkbox" ${index < 3 ? 'checked' : ''}><span>${escapeHtml(item)}</span></label>`).join('')}<div class="policy-note"><strong>策略命中顺序</strong><p>先匹配工具风险，再匹配目标资源，最后落到 Agent 自身权限。所有拒绝项写入审计日志。</p></div></section></div></main>`;
  }

  function agentToolsView() {
    const tools = agentToolOptions();
    return `<main class="workbench-main agent-main"><div class="workbench-head"><div><h1>工具权限</h1><p class="head-subcopy">按 Agent 查看工具授权。权限值可在“Agent 配置”页直接修改，这里做集中总览。</p></div><button class="outline-action" type="button" data-agent-add>${navIcon('plus')}添加 Agent</button></div><section class="agent-section"><div class="section-title-row"><h2>权限总览</h2><span>${agentConfigs.length} agents</span></div><div class="tool-matrix"><div class="tool-matrix-head"><span>Agent</span>${tools.map(tool => `<span>${escapeHtml(tool)}</span>`).join('')}</div>${agentConfigs.map(agent => `<button class="tool-matrix-row" type="button" data-agent-select="${escapeHtml(agent.id)}"><span class="tool-agent-cell">${agentSymbol(agent)}<strong>${escapeHtml(agent.name)}</strong></span>${tools.map(tool => `<em class="${permissionClass(agent.tools[tool])}">${escapeHtml(agent.tools[tool] || '需确认')}</em>`).join('')}</button>`).join('')}</div></section><div class="permission-legend"><span><i class="allow"></i>允许: 低风险直接执行</span><span><i class="confirm"></i>需确认: 进入用户审批</span><span><i class="deny"></i>禁止: 不下发工具调用</span></div></main>`;
  }

  function agentModelsView() {
    const models = [
      ['DeepSeek-V4-Pro', '默认', '长上下文推理与代码实现', 'Builder, Reviewer, Deployer'],
      ['kimi-k2.6', '备选', '前端视觉和多模态审查', 'Browser QA'],
      ['glm-5.1', '备选', '中文文档和知识整理', 'Docs Librarian'],
      ['gpt-5-codex', '实验', '复杂代码任务和工具编排', 'Researcher']
    ];
    return `<main class="workbench-main agent-main"><div class="workbench-head"><div><h1>模型配置</h1><p class="head-subcopy">定义可选模型、默认用途和 Agent 分配。当前 demo 只修改前端展示状态。</p></div><button class="outline-action" type="button">${navIcon('plus')}添加模型</button></div><div class="model-grid">${models.map(([name, state, desc, agents]) => `<article class="model-card"><div class="market-icon">${marketInitials(name)}</div><div><h2>${escapeHtml(name)}</h2><p>${escapeHtml(desc)}</p><small>${escapeHtml(agents)}</small></div><span>${escapeHtml(state)}</span></article>`).join('')}</div><section class="agent-section model-routing"><div class="section-title-row"><h2>路由规则</h2><span>priority</span></div>${agentConfigs.map(agent => `<button class="model-route-row" type="button" data-agent-select="${escapeHtml(agent.id)}">${agentSymbol(agent)}<div><strong>${escapeHtml(agent.name)}</strong><small>${escapeHtml(agent.role)} · ${escapeHtml(agent.mode)}</small></div><em>${escapeHtml(agent.model)}</em></button>`).join('')}</section><section class="agent-section model-health"><div class="section-title-row"><h2>模型健康</h2><span>mock</span></div>${[['DeepSeek-V4-Pro','可用','延迟 680ms'],['kimi-k2.6','可用','视觉评审优先'],['gpt-5-codex','实验','需要手动选择']].map(([name,state,meta]) => `<div class="model-health-row"><strong>${escapeHtml(name)}</strong><span>${escapeHtml(state)}</span><em>${escapeHtml(meta)}</em></div>`).join('')}</section></main>`;
  }

  function agentAuditView() {
    const rows = [
      ['14:59', 'Builder', 'Write File', '需要确认', 'migrations/0007_chat_threads.sql'],
      ['14:57', 'Reviewer', 'Git Diff', '允许', 'desktop/app.js'],
      ['14:52', 'Browser QA', 'Browser Screenshot', '允许', '/agenthub-desktop/preview.html'],
      ['14:41', 'Researcher', 'Shell', '禁止', '外部网络检索未授权']
    ];
    return `<main class="workbench-main agent-main"><div class="workbench-head"><div><h1>审计日志</h1><p class="head-subcopy">记录 Agent 工具调用、审批结果和目标资源，用于 demo 中展示治理闭环。</p></div><button class="outline-action" type="button">${navIcon('download')}导出日志</button></div><div class="audit-filter-bar"><button class="active" type="button">全部</button><button type="button">需确认</button><button type="button">禁止</button><button type="button">今天</button></div><section class="agent-section audit-section"><div class="audit-head"><span>时间</span><span>Agent</span><span>工具</span><span>结果</span><span>目标</span></div>${rows.map(([time, agent, tool, result, target]) => `<button class="audit-row" type="button"><time>${escapeHtml(time)}</time><strong>${escapeHtml(agent)}</strong><span>${escapeHtml(tool)}</span><em class="${permissionClass(result)}">${escapeHtml(result)}</em><small>${escapeHtml(target)}</small></button>`).join('')}</section></main>`;
  }

  function agentConfigRow(agent) {
    return `<button class="agent-config-row ${agent.id === currentAgentId ? 'selected' : ''}" type="button" data-agent-select="${escapeHtml(agent.id)}">${agentSymbol(agent)}<div><strong>${escapeHtml(agent.name)}</strong><span>${escapeHtml(agent.role)} · ${escapeHtml(agent.engine)}</span><small>${escapeHtml(agent.skills.join(' · ') || '未配置 skill')}</small></div><em>${escapeHtml(agent.model)}</em><span class="state ${escapeHtml(agent.state)}"></span></button>`;
  }

  function agentEditPanel(agent) {
    const tools = agentToolOptions();
    return `<aside class="agent-detail agent-edit-panel"><div class="detail-head editable">${agentSymbol(agent)}<div><h2>${escapeHtml(agent.name)}</h2><span>${escapeHtml(agent.role)} Agent</span></div><span class="agent-save-state" data-agent-save-state>已同步</span></div><div class="agent-runtime-line"><span class="state ${escapeHtml(agent.state)}"></span><strong>${escapeHtml(agent.engine)}</strong><em>${escapeHtml(agent.model)}</em></div><div class="agent-edit-grid">
      ${agentInput('名称', 'name', agent.name)}
      ${agentInput('职责', 'role', agent.role)}
      ${agentSelect('运行引擎', 'engine', agent.engine, ['Claude Code', 'DeepSeek', 'Codex', 'Browser Worker'])}
      ${agentSelect('默认模型', 'model', agent.model, ['DeepSeek-V4-Pro', 'kimi-k2.6', 'glm-5.1', 'gpt-5-codex'])}
      ${agentSelect('运行模式', 'mode', agent.mode, ['Plan → Code', 'Review', 'Research', 'Deploy', 'Autonomous'])}
      ${agentSelect('状态', 'state', agent.state, ['running', 'ready', 'idle', 'waiting'])}
      ${agentInput('审批策略', 'approval', agent.approval)}
      ${agentInput('上下文范围', 'scope', agent.scope)}
    </div><section class="agent-skill-editor"><div class="section-title-row"><h3>Skills</h3><span>${agent.skills.length} enabled</span></div><div class="skill-chip-grid">${agentSkillOptions().map(skill => `<button class="skill-chip ${agent.skills.includes(skill) ? 'active' : ''}" type="button" data-agent-skill="${escapeHtml(skill)}">${escapeHtml(skill)}</button>`).join('')}</div></section><section class="tool-scope editable-tools"><div class="section-title-row"><h3>工具权限</h3><span>Allow / Confirm / Deny</span></div>${tools.map(tool => toolPermissionRow(tool, agent.tools[tool] || '需确认')).join('')}</section><section class="agent-mini-log"><div class="section-title-row"><h3>最近运行</h3><span>3 events</span></div>${agentRecentEvents(agent).map(([time, text]) => `<div><time>${escapeHtml(time)}</time><span>${escapeHtml(text)}</span></div>`).join('')}</section><div class="agent-edit-actions"><button class="btn btn-p" type="button" data-agent-save>保存配置</button><button class="btn btn-s" type="button" data-agent-duplicate>复制 Agent</button><button class="btn btn-d" type="button" data-agent-delete ${agentConfigs.length <= 1 ? 'disabled' : ''}>删除</button></div></aside>`;
  }

  function agentRecentEvents(agent) {
    const name = agent.name || 'Agent';
    return [['14:59', `${name} 同步配置到本地 demo 状态`], ['14:57', `${name} 刷新工具权限矩阵`], ['14:52', `${name} 记录模型路由检查`]];
  }

  function agentInput(label, field, value) {
    return `<label>${escapeHtml(label)}<input data-agent-field="${escapeHtml(field)}" value="${escapeHtml(value)}"></label>`;
  }

  function agentSelect(label, field, value, options) {
    return `<label>${escapeHtml(label)}<select data-agent-field="${escapeHtml(field)}">${options.map(option => `<option value="${escapeHtml(option)}" ${option === value ? 'selected' : ''}>${escapeHtml(option)}</option>`).join('')}</select></label>`;
  }

  function toolPermissionRow(tool, value) {
    return `<div class="scope-row editable"><span>${escapeHtml(tool)}</span><div class="permission-segment">${['允许', '需确认', '禁止'].map(option => `<button class="${option === value ? 'active' : ''}" type="button" data-tool-permission="${escapeHtml(tool)}" data-permission-value="${escapeHtml(option)}">${escapeHtml(option)}</button>`).join('')}</div></div>`;
  }

  function agentSkillOptions() {
    return ['Read File', 'Write File', 'Shell', 'Git Diff', 'Browser Screenshot', 'Web 摘要', '文档库', '引用整理', '构建', '预览', '产物归档'];
  }

  function agentToolOptions() {
    return ['Read File', 'Write File', 'Shell', 'Git Diff', 'Browser Screenshot'];
  }

  function getSelectedAgent() {
    let agent = agentConfigs.find(item => item.id === currentAgentId);
    if (!agent) {
      agent = agentConfigs[0];
      currentAgentId = agent?.id || '';
    }
    return agent;
  }

  function agentInitial(agent) {
    return (agent.name || 'A').slice(0, 1).toUpperCase();
  }

  function agentSymbol(agent) {
    return `<div class="agent-symbol" style="background:${escapeHtml(agentColor(agent))}">${escapeHtml(agentInitial(agent))}</div>`;
  }

  function agentColor(agent) {
    const key = (agent.id || agent.name || '').toLowerCase();
    if (key.includes('builder')) return 'var(--role-builder)';
    if (key.includes('reviewer')) return 'var(--role-reviewer)';
    if (key.includes('researcher')) return 'var(--role-researcher)';
    if (key.includes('deployer') || key.includes('release')) return 'var(--role-deployer)';
    if (key.includes('security')) return 'var(--danger)';
    if (key.includes('browser')) return 'var(--role-deployer)';
    if (key.includes('data')) return 'var(--warning)';
    return 'var(--primary)';
  }

  function uniqueAgentId(prefix = 'agent') {
    selectableSerial += 1;
    return `${prefix}-${Date.now()}-${selectableSerial}`;
  }

  function createAgentConfig(base = {}) {
    const id = base.id || uniqueAgentId('agent');
    return {
      id,
      name: base.name || 'New Agent',
      role: base.role || '自定义协作',
      engine: base.engine || 'Claude Code',
      model: base.model || 'DeepSeek-V4-Pro',
      mode: base.mode || 'Plan → Code',
      approval: base.approval || '写文件前确认',
      scope: base.scope || '当前项目',
      state: base.state || 'ready',
      skills: [...(base.skills || ['Read File', 'Git Diff'])],
      tools: { ...Object.fromEntries(agentToolOptions().map(tool => [tool, '需确认'])), ...(base.tools || {}) }
    };
  }

  function renderAgentConfigPane() {
    currentAgentPane = 'installed';
    renderWorkbench('agents', currentAgentPane);
  }

  function markAgentDirty() {
    const state = document.querySelector('[data-agent-save-state]');
    if (state) {
      state.textContent = '未保存';
      state.classList.add('dirty');
    }
  }

  function setAgentField(field, value) {
    const agent = getSelectedAgent();
    if (!agent || !field) return;
    agent[field] = value;
    markAgentDirty();
  }

  function toggleAgentSkill(skill) {
    const agent = getSelectedAgent();
    if (!agent || !skill) return;
    agent.skills = agent.skills.includes(skill)
      ? agent.skills.filter(item => item !== skill)
      : [...agent.skills, skill];
    renderAgentConfigPane();
    markAgentDirty();
  }

  function setToolPermission(tool, value) {
    const agent = getSelectedAgent();
    if (!agent || !tool || !value) return;
    agent.tools[tool] = value;
    renderAgentConfigPane();
    markAgentDirty();
  }

  function addAgentConfig() {
    const agent = createAgentConfig({ name: `Agent ${agentConfigs.length + 1}` });
    agentConfigs.unshift(agent);
    currentAgentId = agent.id;
    renderAgentConfigPane();
    markAgentDirty();
  }

  function duplicateAgentConfig() {
    const agent = getSelectedAgent();
    if (!agent) return;
    const copy = createAgentConfig({
      ...agent,
      id: uniqueAgentId('agent'),
      name: `${agent.name} Copy`,
      skills: [...agent.skills],
      tools: { ...agent.tools },
      state: 'ready'
    });
    agentConfigs.splice(agentConfigs.findIndex(item => item.id === agent.id) + 1, 0, copy);
    currentAgentId = copy.id;
    renderAgentConfigPane();
    markAgentDirty();
  }

  function deleteAgentConfig() {
    if (agentConfigs.length <= 1) return;
    const index = agentConfigs.findIndex(item => item.id === currentAgentId);
    if (index < 0) return;
    agentConfigs.splice(index, 1);
    currentAgentId = agentConfigs[Math.max(0, index - 1)]?.id || agentConfigs[0]?.id || '';
    renderAgentConfigPane();
    markAgentDirty();
  }

  function saveAgentConfig() {
    renderAgentConfigPane();
  }

  function installMarketAgent(name, desc, tag) {
    const agent = createAgentConfig({
      name,
      role: tag || '模板 Agent',
      mode: tag === '测试' ? 'Review' : tag === '发布' ? 'Deploy' : tag === '数据' ? 'Research' : 'Plan → Code',
      approval: tag === '安全' || tag === '发布' ? '关键操作前确认' : '写文件前确认',
      scope: desc || '当前项目',
      skills: marketSkillsFor(tag),
      tools: marketToolsFor(tag)
    });
    agentConfigs.unshift(agent);
    currentAgentId = agent.id;
    renderAgentConfigPane();
    markAgentDirty();
  }

  function marketSkillsFor(tag) {
    const map = {
      文档: ['Read File', 'Write File', '文档库', '引用整理'],
      数据: ['Read File', 'Shell', '文档库'],
      测试: ['Read File', 'Git Diff', 'Browser Screenshot'],
      发布: ['Read File', 'Write File', 'Shell', 'Git Diff', '产物归档'],
      安全: ['Read File', 'Git Diff', '引用整理']
    };
    return map[tag] || ['Read File', 'Git Diff'];
  }

  function marketToolsFor(tag) {
    const tools = Object.fromEntries(agentToolOptions().map(tool => [tool, '需确认']));
    if (tag === '文档') return { ...tools, 'Read File': '允许', 'Write File': '允许', 'Git Diff': '允许' };
    if (tag === '数据') return { ...tools, 'Read File': '允许', Shell: '需确认' };
    if (tag === '测试') return { ...tools, 'Read File': '允许', 'Git Diff': '允许', 'Browser Screenshot': '允许' };
    if (tag === '发布') return { ...tools, 'Read File': '允许', 'Write File': '需确认', Shell: '需确认', 'Git Diff': '允许', 'Browser Screenshot': '允许' };
    if (tag === '安全') return { ...tools, 'Read File': '允许', 'Write File': '禁止', Shell: '禁止', 'Git Diff': '允许' };
    return tools;
  }

  function permissionClass(value) {
    if (value === '允许' || value === '默认允许') return 'allow';
    if (value === '禁止') return 'deny';
    return 'confirm';
  }

  function agentMarketView(market) {
    const featured = market.slice(0, 3);
    const remaining = market.slice(3);
    return `<main class="workbench-main agent-main agent-market-main"><div class="workbench-head"><div><h1>Agent 市场</h1><p class="head-subcopy">从 TokenDance 模板库安装可复用 Agent，不影响已安装配置。</p></div><button class="outline-action">发布模板</button></div><div class="market-toolbar"><input class="market-search" type="search" placeholder="搜索模板、能力或场景" aria-label="搜索 Agent 模板、能力或场景"><div class="market-cats">${['推荐','研发','文档','测试','安全','发布'].map((x,i)=>`<button class="${i===0?'active':''}" type="button">${x}</button>`).join('')}</div></div><section class="agent-section market-featured"><div class="section-title-row"><h2>推荐模板</h2><span>精选</span></div><div class="market-grid featured">${featured.map(([name, desc, tag, detail]) => marketCard(name, desc, tag, detail)).join('')}</div></section><section class="agent-section market-list-section"><div class="section-title-row"><h2>全部模板</h2><span>${market.length} templates</span></div><div class="market-list">${remaining.map(([name, desc, tag, detail]) => `<button class="market-list-row" type="button" data-market-install="${escapeHtml(name)}" data-market-desc="${escapeHtml(desc)}" data-market-tag="${escapeHtml(tag)}"><div class="market-icon">${marketInitials(name)}</div><div><strong>${escapeHtml(name)}</strong><span>${escapeHtml(desc)}</span></div><em>${escapeHtml(tag)}</em><small>${escapeHtml(detail)}</small><b>安装</b></button>`).join('')}</div></section></main>`;
  }

  function marketCard(name, desc, tag, detail) {
    return `<article class="market-card"><div class="market-card-head"><div class="market-icon">${marketInitials(name)}</div><span>${escapeHtml(tag)}</span></div><h3>${escapeHtml(name)}</h3><p>${escapeHtml(desc)}</p><small>${escapeHtml(detail)}</small><div><button type="button" data-market-install="${escapeHtml(name)}" data-market-desc="${escapeHtml(desc)}" data-market-tag="${escapeHtml(tag)}">安装</button><button type="button">预览</button></div></article>`;
  }

  function marketInitials(name) {
    return name.split(' ').map(word => word[0]).join('').slice(0, 2);
  }

  function projectsView() {
    const projects = projectDirectory();
    const active = projects[0];
    return `<section class="workbench projects-page">
      <aside class="workbench-nav project-nav">
        <div class="workbench-title">项目</div>
        <input class="workbench-search" placeholder="搜索项目" aria-label="搜索项目">
        <div class="nav-caption">项目空间</div>
        ${projects.map((project, index) => `<button class="project-nav-row ${index === 0 ? 'active' : ''}" type="button">
          <span class="project-nav-icon">${navIcon(index === 0 ? 'grid' : 'folder')}</span>
          <span><strong>${escapeHtml(project.name)}</strong><small>${escapeHtml(project.desc)}</small></span>
          <em>${escapeHtml(project.status)}</em>
        </button>`).join('')}
        <div class="nav-caption">视图</div>
        <div class="project-filter-list">
          ${[['全部项目','grid'], ['运行中','running'], ['已完成','done'], ['归档','archive']].map(([label, icon], index) => `<button class="project-filter ${index === 0 ? 'active' : ''}" type="button"><span>${navIcon(icon)}</span>${label}</button>`).join('')}
        </div>
      </aside>
      <main class="workbench-main project-main">
        <div class="project-detail-head">
          <div>
            <h1>${escapeHtml(active.name)}</h1>
            <p>${escapeHtml(active.desc)} · ${escapeHtml(active.meta)}</p>
          </div>
          <div class="project-head-actions">
            <span>${escapeHtml(active.status)}</span>
            <button class="outline-action" type="button">新建项目</button>
          </div>
        </div>
        <div class="project-tabs">
          ${[['概览','home'], ['运行','running'], ['产物','package'], ['归档','archive'], ['设置','tools']].map(([label, icon], index) => `<button class="${index === 0 ? 'active' : ''}" type="button">${navIcon(icon)}${label}</button>`).join('')}
        </div>
        ${projectDetail(active)}
      </main>
    </section>`;
  }

  function projectDirectory() {
    return [
      {
        name: 'AI 游戏项目',
        desc: '深度研究团队 · 5 人',
        status: '研究中',
        meta: '3 runs',
        members: ['Demo User', 'Johnny', 'Trump', 'Builder', 'Researcher'],
        announcement: '题材方向已收敛到二次元卡牌 Roguelite，下一步生成 prototype checklist。',
        runs: [['题材方向研究', '运行中', 'Researcher', '35%'], ['玩法拆解', '已完成', 'Builder', '8 docs'], ['原型清单', '排队中', 'Orchestrator', '待启动']],
        files: [['md', 'game-research-brief.md'], ['xlsx', '竞品矩阵.xlsx'], ['md', 'prototype-tasks.md']],
        feed: [['16:20', 'Researcher 更新题材方向'], ['15:42', 'Johnny 上传竞品矩阵'], ['14:25', 'Builder 完成玩法拆解']]
      },
      {
        name: '文档重构',
        desc: '产物归档完成',
        status: '待归档确认',
        meta: '12 docs',
        members: ['Demo User', 'Johnny', 'Reviewer'],
        announcement: 'README、roadmap、handoff 已完成，Reviewer 正在做最终归档确认。',
        runs: [['README 结构更新', '已完成', 'Builder', '12 files'], ['Handoff 生成', '已完成', 'Deployer', '3 docs'], ['归档审查', '运行中', 'Reviewer', '72%']],
        files: [['md', 'docs-refactor-handoff.md'], ['md', 'README.md'], ['md', 'roadmap.md']],
        feed: [['12:20', 'Reviewer 补充归档建议'], ['11:54', 'README 入口整理完成'], ['11:36', 'roadmap 旧内容完成归档']]
      }
    ];
  }

  function projectDetail(project) {
    return `<div class="project-detail-layout">
      <section class="project-announcement">
        <span class="announcement-mark"></span>
        <div><strong>${navIcon('notes')}项目公告</strong><p>${escapeHtml(project.announcement)}</p></div>
        <button type="button">编辑</button>
      </section>
      <section class="project-members-card">
        <div class="section-title-row"><h2>${navIcon('users')}成员</h2><span>${project.members.length} people</span></div>
        <div class="project-members">${project.members.map(name => `<span>${escapeHtml(name)}</span>`).join('')}</div>
      </section>
      <section class="project-detail-panel project-runs-panel">
        <div class="section-title-row"><h2>${navIcon('running')}项目运行</h2><span>${escapeHtml(project.meta)}</span></div>
        ${project.runs.map(([name, state, owner, meta]) => `<button class="project-run" type="button"><span class="state ${stateClass(state)}"></span><strong>${escapeHtml(name)}</strong><small>${escapeHtml(owner)}</small><em>${escapeHtml(meta)}</em></button>`).join('')}
      </section>
      <section class="project-detail-panel">
        <div class="section-title-row"><h2>${navIcon('package')}产物</h2><span>${project.files.length} files</span></div>
        ${project.files.map(([type, name]) => `<button class="project-artifact" type="button">${fileIcon(type, name)}<span>${escapeHtml(name)}</span></button>`).join('')}
      </section>
      <section class="project-detail-panel project-feed">
        <div class="section-title-row"><h2>${navIcon('notes')}最近动态</h2><span>Today</span></div>
        ${project.feed.map(([time, text]) => `<div class="feed-row"><time>${escapeHtml(time)}</time><span>${escapeHtml(text)}</span></div>`).join('')}
      </section>
    </div>`;
  }

  function settingsView(pane = 'appearance') {
    const nav = [['appearance', '外观', 'palette'], ['notify', '通知', 'bell'], ['agent', 'Agent 默认值', 'agent'], ['local', '本地开发', 'laptop'], ['states', '状态组件', 'states']];
    const activePane = nav.some(([id]) => id === pane) ? pane : 'appearance';
    return `<section class="workbench settings-page"><aside class="workbench-nav settings-nav"><div class="workbench-title">设置</div><input class="workbench-search" placeholder="搜索设置项" aria-label="搜索设置项">${nav.map(([id, label, icon]) => `<button class="nav-row ${activePane === id ? 'active' : ''}" type="button" data-settings-pane="${id}">${navGlyph(icon)}${label}</button>`).join('')}<div class="nav-caption">当前空间</div>${settingsScopeRow('AgentHub Desktop', '桌面设计 demo')}${settingsScopeRow('TokenDance', '组织空间')}${settingsScopeRow('Demo User', '当前用户')}</aside>${settingsContent(activePane)}</section>`;
  }

  function settingsScopeRow(title, meta) {
    return `<div class="settings-scope-row"><strong>${escapeHtml(title)}</strong><span>${escapeHtml(meta)}</span></div>`;
  }

  function settingsContent(pane) {
    const config = {
      appearance: ['外观', '统一控制应用主题、密度、动画和 Agent 运行块的默认呈现方式。', settingsAppearance()],
      notify: ['通知', '管理 Agent 运行、审批、项目群和云文档更新的提醒策略。', settingsNotify()],
      agent: ['Agent 默认值', '设置新会话默认模型、工具权限、审批策略和运行记录展示方式。', settingsAgentDefaults()],
      local: ['本地开发', '配置本地 Vite 预览、工作目录、日志和设计 demo 调试开关。', settingsLocalDev()],
      states: ['状态组件', '统一空状态、无效状态、404 和错误恢复样式，避免各页面自行发挥。', settingsStates()]
    }[pane];
    return `<main class="workbench-main settings-main"><div class="workbench-head"><div><h1>${config[0]}</h1><p class="head-subcopy">${config[1]}</p></div><button class="icon-action" type="button" aria-label="设置更多">${navIcon('settings')}</button></div>${config[2]}</main>`;
  }

  function settingsAppearance() {
    return `${settingsSection('界面', [
      settingsRow('主题', '默认浅色；左下角主题按钮只负责快速切换当前预览。', settingSegment(['跟随系统', '浅色', '深色'], '浅色')),
      settingsRow('消息密度', '聊天列表、气泡和 Agent 运行块保持紧凑但可扫描。', settingSegment(['紧凑', '标准', '宽松'], '标准')),
      settingsRow('运行步骤默认状态', '工具调用、文件编辑和深度思考默认折叠，只显示摘要。', settingSegment(['折叠', '展开'], '折叠')),
      settingsRow('动画强度', '折叠展开使用 150-200ms 的透明度和位移动画。', settingSegment(['减少', '标准'], '标准'))
    ])}${settingsSection('布局', [
      settingsRow('右侧概览', '新聊天默认显示，用户可从聊天头部收起。', settingSwitch(true, '右侧概览')),
      settingsRow('连续 Agent 头像', '连续发送时只显示第一条头像，后续消息按气泡列对齐。', settingSwitch(true, '连续 Agent 头像')),
      settingsRow('Composer 宽度', '随右侧概览折叠状态自适应，不使用固定硬编码宽度。', settingValue('自适应'))
    ])}`;
  }

  function settingsNotify() {
    return `${settingsSection('运行提醒', [
      settingsRow('任务完成', 'Builder、Reviewer、Deployer 完成后在当前会话内提示。', settingSwitch(true, '任务完成通知')),
      settingsRow('审批请求', '写文件、部署、外部调用等中高风险操作强提醒。', settingSegment(['静默', '横幅', '强提醒'], '强提醒')),
      settingsRow('失败和阻塞', '失败、超时、权限不足统一进入通知中心。', settingSwitch(true, '失败和阻塞通知'))
    ])}${settingsSection('协作提醒', [
      settingsRow('项目群消息', '项目成员提及、公告更新和产物变更。', settingSegment(['全部', '提及', '关闭'], '提及')),
      settingsRow('云文档更新', '评论、权限请求、归档状态和分享失效。', settingSegment(['全部', '重要', '关闭'], '重要')),
      settingsRow('免打扰', '保留紧急审批，其余提醒压到侧栏角标。', settingValue('23:30 - 09:00'))
    ])}`;
  }

  function settingsAgentDefaults() {
    return `${settingsSection('默认运行配置', [
      settingsRow('默认模型', '新 Agent 会话默认使用的模型徽标。', settingValue('DeepSeek-V4-Pro')),
      settingsRow('默认执行器', 'Builder 会话显示 Claude Code，其他 Agent 可单独覆盖。', settingValue('Claude Code')),
      settingsRow('工具调用展示', 'Read、rg、Shell、Write、Browser 等工具以统一步骤块渲染。', settingSegment(['摘要', '详情'], '摘要')),
      settingsRow('深度思考', '运行中展示摘要，展开后显示完整推理块。', settingSegment(['隐藏', '摘要', '完整'], '摘要'))
    ])}${settingsSection('权限策略', [
      settingsPermissionRow('Read', '允许', '读取仓库文件和设计文档'),
      settingsPermissionRow('Write', '需确认', '写入源码、样式、配置'),
      settingsPermissionRow('Shell', '需确认', '运行本地命令和验证脚本'),
      settingsPermissionRow('Browser', '允许', '打开本地预览和截图验证')
    ])}`;
  }

  function settingsLocalDev() {
    return `${settingsSection('本地预览', [
      settingsRow('预览地址', '用于展示 AgentHub Desktop 静态设计 demo。', settingPath('/agenthub-desktop/preview.html')),
      settingsRow('工作区', '当前设计 demo 仓库路径。', settingPath('~/TokenDance/agenthub-design')),
      settingsRow('目标项目', '后续迁移到真实 AgentHub Desktop 的参考项目。', settingPath('~/TokenDance/AgentHub')),
      settingsRow('热更新覆盖层', '保留 Vite 错误 overlay，开发时能直接看到语法问题。', settingSwitch(true, '热更新覆盖层'))
    ])}${settingsSection('调试', [
      settingsRow('视觉 QA', '需要时用浏览器截图检查桌面和窄宽布局。', settingValue('按需')),
      settingsRow('日志级别', '仅 demo 前端事件和交互状态。', settingSegment(['错误', '标准', '详细'], '标准')),
      settingsRow('设计系统校验', '重大 UI 改动后再跑设计治理脚本，日常迭代保持轻量。', settingValue('手动'))
    ])}`;
  }

  function settingsStates() {
    return `${settingsSection('状态策略', [
      settingsRow('空状态', '说明当前为空，并提供一个明确下一步。', settingSwitch(true, '空状态')),
      settingsRow('无效状态', '链接失效、权限不足和数据过期使用 warning 语义。', settingSwitch(true, '无效状态')),
      settingsRow('404 状态', '项目归档、页面移动或不存在时给出返回路径。', settingSwitch(true, '404 状态'))
    ])}<section class="state-system settings-state-system"><div class="section-title-row"><h2>状态组件预览</h2><span>Design System</span></div><div class="state-grid">${statePanel('empty','空列表','还没有云文档','创建第一份文档或从本地上传文件。','新建文档')}${statePanel('invalid','无效状态','链接已失效','该分享链接过期，或你没有访问权限。','请求权限')}${statePanel('missing','404','页面不存在','该项目页可能已归档、删除或移动。','返回项目')}</div></section>`;
  }

  function settingsSection(title, rows) {
    return `<section class="settings-section"><div class="section-title-row"><h2>${escapeHtml(title)}</h2><span>${rows.length} items</span></div><div class="settings-list">${rows.join('')}</div></section>`;
  }

  function settingsRow(title, copy, control) {
    return `<div class="settings-row"><div><strong>${escapeHtml(title)}</strong><span>${escapeHtml(copy)}</span></div><div class="settings-control">${control}</div></div>`;
  }

  function settingsPermissionRow(tool, value, copy) {
    return `<div class="settings-row permission-row"><div><strong>${escapeHtml(tool)}</strong><span>${escapeHtml(copy)}</span></div><div class="settings-control">${settingSegment(['允许', '需确认', '禁止'], value)}</div></div>`;
  }

  function settingValue(value) {
    return `<button class="outline-action setting-value" type="button">${escapeHtml(value)}</button>`;
  }

  function settingPath(value) {
    return `<div class="setting-path"><code>${escapeHtml(value)}</code><button type="button" aria-label="复制路径">${navIcon('copy')}</button></div>`;
  }

  function settingSwitch(active, label) {
    return `<button class="setting-switch ${active ? 'active' : ''}" type="button" role="switch" aria-checked="${active ? 'true' : 'false'}" aria-label="${active ? '关闭' : '开启'}${escapeHtml(label)}"><span></span></button>`;
  }

  function settingSegment(options, active) {
    return `<div class="setting-segment">${options.map(option => `<button class="${option === active ? 'active' : ''}" type="button">${escapeHtml(option)}</button>`).join('')}</div>`;
  }

  function statePanel(kind, label, title, copy, action) {
    return `<article class="state-panel ${kind}" aria-label="${escapeHtml(label)}"><div class="state-mark" aria-hidden="true">${stateIcon(kind)}</div><h3>${escapeHtml(title)}</h3><p>${escapeHtml(copy)}</p><button type="button">${escapeHtml(action)}</button></article>`;
  }

  function profileDirectory() {
    return {
      'demo-user': {
        type: 'account',
        name: 'Demo User',
        subtitle: 'TokenDance',
        badge: '当前用户',
        avatar: 'D',
        color: 'var(--primary)',
        status: '在线',
        role: 'Owner',
        org: 'TokenDance',
        link: 'agenthub://user/demo-user',
        actions: ['编辑资料', '复制链接'],
        meta: [['组织', 'TokenDance'], ['角色', 'Owner'], ['状态', '在线']],
        signature: '输入你的个性签名...',
        accountRows: [
          ['我的个人名片', 'user'],
          ['我的二维码与链接', 'qrcode'],
          ['登录更多账号', 'plus'],
          ['divider'],
          ['帮助与客服', 'help', 'external'],
          ['设置', 'settings'],
          ['退出登录', 'logout', 'danger'],
          ['divider'],
          ['管理后台', 'admin', 'external']
        ],
        spaces: [
          ['AgentHub Desktop', '桌面设计 demo'],
          ['TokenDance', '组织空间'],
          ['Demo User', '当前用户']
        ]
      },
      johnny: {
        type: 'user',
        name: 'Johnny',
        subtitle: 'AgentHub Desktop',
        badge: '维护者',
        avatar: 'J',
        color: 'linear-gradient(135deg, #2f8f73, #62b58b)',
        status: '刚刚活跃',
        role: 'Maintainer',
        org: 'TokenDance',
        link: 'agenthub://user/johnny',
        chatId: 'johnny',
        actions: ['发送消息', '复制链接'],
        meta: [['组织', 'TokenDance'], ['角色', 'Maintainer'], ['状态', '刚刚活跃']]
      },
      trump: {
        type: 'user',
        name: 'Trump',
        subtitle: '设计评审',
        badge: '协作者',
        avatar: 'T',
        color: 'linear-gradient(135deg, #8f6b2f, #d0a14d)',
        status: '今天 10:18',
        role: 'Collaborator',
        org: 'TokenDance',
        link: 'agenthub://user/trump',
        chatId: 'trump',
        actions: ['发送消息', '复制链接'],
        meta: [['组织', 'TokenDance'], ['角色', 'Collaborator'], ['状态', '今天 10:18']]
      },
      builder: agentProfile('Builder', 'B', 'var(--role-builder)', '代码实现 Agent', 'B0 SQLite 迁移', 'builder'),
      deployer: agentProfile('Deployer', 'D', 'var(--role-deployer)', '预览与发布 Agent', '静态预览发布', 'deployer'),
      orchestrator: agentProfile('Orchestrator', 'O', 'var(--role-orchestrator)', '任务编排 Agent', '前端重构任务', 'orchestrator'),
      reviewer: agentProfile('Reviewer', 'R', 'var(--role-reviewer)', '代码审查 Agent', '代码审查', 'reviewer'),
      researcher: agentProfile('Researcher', 'R', 'var(--role-researcher)', '资料研究 Agent', '题材方向研究', 'project-ai'),
      'agent-collab': groupProfile('Agent 协作群', 'A', 'B0 SQLite 迁移 · 4 Agents', '协作运行中', 'agent-collab'),
      'project-ai': groupProfile('AI 游戏项目', 'P', '深度研究团队 · 5 人', '研究中', 'project-ai'),
      'project-docs': groupProfile('文档重构', 'W', '产物归档完成', '待归档确认', 'project-docs')
    };
  }

  function agentProfile(name, avatar, color, subtitle, task, chatId) {
    return {
      type: 'agent',
      name,
      subtitle: 'Claude Code',
      badge: 'Agent',
      avatar,
      color,
      status: '运行中',
      chatId,
      actions: ['发送消息', '查看配置'],
      meta: [['职责', subtitle], ['模型', 'DeepSeek-V4-Pro'], ['当前任务', task], ['权限', '读写文件 · Shell · Git Diff']]
    };
  }

  function groupProfile(name, avatar, subtitle, status, chatId) {
    return {
      type: 'group',
      name,
      subtitle,
      badge: '项目群聊',
      avatar,
      color: 'var(--surface-highest)',
      status,
      chatId,
      actions: ['打开项目', '云文档'],
      meta: [['组织', 'TokenDance'], ['状态', status], ['成员', name === 'AI 游戏项目' ? 'Demo User · Johnny · Trump · Builder · Researcher' : 'Demo User · Johnny · Reviewer']]
    };
  }

  function closestEventTarget(event, selector) {
    const target = event.target;
    return target?.closest?.(selector) || target?.parentElement?.closest?.(selector) || null;
  }

  function profileIdForName(name) {
    const map = {
      'Demo User': 'demo-user',
      Johnny: 'johnny',
      Trump: 'trump',
      Builder: 'builder',
      Deployer: 'deployer',
      Orchestrator: 'orchestrator',
      Reviewer: 'reviewer',
      Researcher: 'researcher',
      'AI 游戏项目': 'project-ai',
      '文档重构': 'project-docs'
    };
    return map[name] || '';
  }

  function profileAttrs(profileId) {
    if (!profileId) return '';
    const profile = profileDirectory()[profileId];
    const label = profile ? `查看 ${profile.name} 资料` : '查看资料';
    return `data-profile="${escapeHtml(profileId)}" role="button" tabindex="0" aria-haspopup="dialog" aria-expanded="false" aria-label="${escapeHtml(label)}"`;
  }

  function openProfilePopover(profileId, anchor) {
    const profile = profileDirectory()[profileId];
    if (!profile || !anchor) return;
    closeProfilePopover();
    document.body.insertAdjacentHTML('beforeend', profilePopover(profileId, profile));
    const popover = document.querySelector('.profile-popover');
    positionProfilePopover(popover, anchor);
    anchor.setAttribute('aria-expanded', 'true');
    requestAnimationFrame(() => popover?.classList.add('open'));
  }

  function closeProfilePopover() {
    document.querySelectorAll('[data-profile][aria-expanded="true"]').forEach(trigger => trigger.setAttribute('aria-expanded', 'false'));
    document.querySelector('.profile-popover')?.remove();
  }

  function positionProfilePopover(popover, anchor) {
    if (!popover || !anchor) return;
    const gap = 10;
    const rect = anchor.getBoundingClientRect();
    const width = popover.classList.contains('profile-account') ? 404 : 352;
    popover.style.width = `${width}px`;
    const measuredHeight = Math.min(popover.getBoundingClientRect().height || 360, window.innerHeight - 28);
    let left = rect.right + gap;
    if (left + width > window.innerWidth - 12) left = rect.left - width - gap;
    left = Math.max(12, Math.min(left, window.innerWidth - width - 12));
    let top = rect.top - 10;
    if (top + measuredHeight > window.innerHeight - 12) top = window.innerHeight - measuredHeight - 12;
    top = Math.max(12, top);
    popover.style.left = `${Math.round(left)}px`;
    popover.style.top = `${Math.round(top)}px`;
  }

  function profilePopover(profileId, profile) {
    if (profile.type === 'account') return accountPopover(profileId, profile);
    return `<section class="profile-popover profile-${escapeHtml(profile.type)}" role="dialog" aria-label="${escapeHtml(profile.name)} 资料卡" tabindex="-1" data-profile-card="${escapeHtml(profileId)}">
      <div class="profile-head">
        <div class="profile-avatar" style="background:${profile.color}">${escapeHtml(profile.avatar)}</div>
        <div class="profile-identity">
          <div class="profile-title-row">
            <h3>${escapeHtml(profile.name)}</h3>
            <span>${escapeHtml(profile.badge)}</span>
          </div>
          <p>${escapeHtml(profile.subtitle)}</p>
        </div>
      </div>
      <div class="profile-actions">
        ${profile.actions.map(action => `<button type="button" data-profile-action="${escapeHtml(action)}">${profileActionIcon(action)}${escapeHtml(action)}</button>`).join('')}
      </div>
      <div class="profile-meta">
        ${profile.meta.map(([label, value]) => `<div class="profile-meta-row"><span>${escapeHtml(label)}</span><strong>${escapeHtml(value)}</strong></div>`).join('')}
      </div>
    </section>`;
  }

  function accountPopover(profileId, profile) {
    return `<section class="profile-popover profile-account" role="dialog" aria-label="${escapeHtml(profile.name)} 账号菜单" tabindex="-1" data-profile-card="${escapeHtml(profileId)}">
      <div class="account-head">
        <div class="profile-avatar account-avatar" style="background:${profile.color}">${escapeHtml(profile.avatar)}</div>
        <div class="profile-identity">
          <div class="profile-title-row">
            <h3>${escapeHtml(profile.name)}</h3>
            <span>${escapeHtml(profile.badge)}</span>
          </div>
          <p>${escapeHtml(profile.org)} · ${escapeHtml(profile.status)}</p>
        </div>
        <button class="account-status" type="button" data-profile-action="切换状态">${navIcon('check')}在线</button>
      </div>
      <button class="account-signature" type="button" data-profile-action="编辑签名">${escapeHtml(profile.signature)}</button>
      <div class="profile-actions account-actions">
        ${profile.actions.map(action => `<button type="button" data-profile-action="${escapeHtml(action)}">${profileActionIcon(action)}${escapeHtml(action)}</button>`).join('')}
      </div>
      <div class="account-menu">
        ${profile.accountRows.map(row => row[0] === 'divider'
          ? '<div class="account-menu-sep" role="separator"></div>'
          : `<button class="account-menu-row ${row[2] === 'danger' ? 'danger' : ''}" type="button" data-profile-action="${escapeHtml(row[0])}">
              <span class="account-menu-icon">${profileActionIcon(row[0])}</span>
              <span>${escapeHtml(row[0])}</span>
              ${row[2] === 'external' ? `<span class="account-menu-tail">${navIcon('external')}</span>` : ''}
            </button>`).join('')}
      </div>
      <div class="account-spaces" aria-label="账号空间">
        ${profile.spaces.map(([name, desc]) => `<div class="account-space-row"><strong>${escapeHtml(name)}</strong><span>${escapeHtml(desc)}</span></div>`).join('')}
      </div>
    </section>`;
  }

  function profileActionIcon(action) {
    if (action.includes('消息')) return navIcon('notes');
    if (action.includes('项目')) return navIcon('grid');
    if (action.includes('云文档')) return navIcon('fileText');
    if (action.includes('配置')) return navIcon('tools');
    if (action.includes('复制')) return navIcon('copy');
    if (action.includes('设置')) return navIcon('settings');
    if (action.includes('登录更多')) return navIcon('plus');
    if (action.includes('退出')) return navIcon('logout');
    if (action.includes('二维码')) return navIcon('qrcode');
    if (action.includes('名片') || action.includes('资料')) return navIcon('user');
    if (action.includes('帮助') || action.includes('客服')) return navIcon('help');
    if (action.includes('管理后台')) return navIcon('grid');
    if (action.includes('状态')) return navIcon('check');
    return navIcon('external');
  }

  function applyProfileAction(action, profileId) {
    const profile = profileDirectory()[profileId];
    if (!profile) return;
    if (action === '发送消息' && profile.chatId) {
      setActiveRail('chat');
      setActiveSidebar(document.querySelector(`.sidebar-item[data-chat="${profile.chatId}"]`));
      renderChat(profile.chatId, 'messages');
      closeProfilePopover();
      return;
    }
    if (action === '打开项目' && profile.chatId) {
      setActiveRail('chat');
      setActiveSidebar(document.querySelector(`.sidebar-item[data-chat="${profile.chatId}"]`));
      renderChat(profile.chatId, 'project');
      closeProfilePopover();
      return;
    }
    if (action === '云文档' && profile.chatId) {
      setActiveRail('chat');
      setActiveSidebar(document.querySelector(`.sidebar-item[data-chat="${profile.chatId}"]`));
      renderChat(profile.chatId, 'docs');
      closeProfilePopover();
      return;
    }
    if (action === '查看配置') {
      currentAgentPane = 'installed';
      setActiveRail('agents');
      renderWorkbench('agents');
      closeProfilePopover();
      return;
    }
    if (action === '设置') {
      setActiveRail('settings');
      renderWorkbench('settings');
      closeProfilePopover();
      return;
    }
    if (action === '复制链接') {
      copyText(profile.link);
      showToast('已复制账号链接');
    } else if (action === '退出登录') {
      showToast('已进入退出登录确认流程');
    } else if (action === '登录更多账号') {
      showToast('已打开多账号登录入口');
    } else if (action === '帮助与客服') {
      showToast('已打开帮助与客服中心');
    } else if (action === '管理后台') {
      showToast('已打开 TokenDance 管理后台');
    } else if (action === '我的二维码与链接') {
      showToast('已打开二维码与邀请链接');
    } else if (action === '我的个人名片') {
      showToast('已打开个人名片');
    } else if (action === '编辑签名') {
      showToast('签名编辑会在账号设置中完成');
    } else if (action === '切换状态') {
      showToast('状态已保持在线');
    }
    const button = document.querySelector(`.profile-popover .profile-actions [data-profile-action="${action}"]`);
    if (button) button.innerHTML = `${profileActionIcon(action)}${action.includes('复制') ? '已复制' : action}`;
  }

  function targetElement(target) {
    return target instanceof Element ? target : target?.parentElement || null;
  }

  function selectableCards() {
    return Array.from(document.querySelectorAll('[data-selectable-card]'))
      .filter(card => card.isConnected && !card.closest('.card-context-menu, .multi-select-bar, .profile-popover, .modal-backdrop'));
  }

  function selectedCards() {
    return selectableCards().filter(card => selectionState.selectedIds.has(card.dataset.selectableCard));
  }

  function visibleSelectableCards() {
    return selectableCards().filter(card => {
      const rect = card.getBoundingClientRect();
      return rect.width > 0 && rect.height > 0 && rect.bottom >= 0 && rect.top <= window.innerHeight;
    });
  }

  function cardById(id) {
    return id ? selectableCards().find(card => card.dataset.selectableCard === id) || null : null;
  }

  function findSelectableCard(target) {
    const element = targetElement(target);
    if (!element || element.closest('.card-context-menu, .multi-select-bar, .profile-popover, .modal-backdrop')) return null;
    return element.closest('[data-selectable-card]') || element.closest(selectableQuery());
  }

  function selectionSurface(target) {
    const element = targetElement(target);
    if (!element || element.closest('.card-context-menu, .multi-select-bar, .profile-popover, .modal-backdrop, .window-chrome, .rail, .sidebar, .inspector')) return null;
    if (element.closest('.composer, .pin-action, .header-btn, .workspace-tab, .workspace-agent-av, .rail-theme')) return null;
    return element.closest('.app, .main, .workspace-header, .transcript, .date-div, .msg, .msg-header, .agent-run-shell, .pin-slot, .workbench-main, .embedded-pane, .project-detail-layout, .doc-table, .member-list, .agent-config-list, .market-list, .project-detail-panel');
  }

  function isNestedInteractive(target, card) {
    const element = targetElement(target);
    if (!element) return false;
    const interactive = element.closest('button, a, input, textarea, select, label, [contenteditable="true"], [data-profile], [data-profile-action], [data-agent-field], [data-tool-permission], [data-agent-skill]');
    return Boolean(interactive && interactive !== card && !interactive.hasAttribute('data-selectable-card'));
  }

  function cardTitle(card) {
    const node = card?.querySelector?.('.tool-name, .deploy-title, .approval-title, .embedded-title strong, .doc-title, .member-name, .market-card h3, strong, h3') || card;
    const text = node?.textContent?.replace(/\s+/g, ' ').trim() || '选中卡片';
    return text.length > 42 ? `${text.slice(0, 42)}...` : text;
  }

  function setContextCard(card) {
    selectionState.contextId = card?.dataset.selectableCard || '';
    syncSelectionClasses();
  }

  function clearContextCard() {
    if (!selectionState.contextId) return;
    selectionState.contextId = '';
    syncSelectionClasses();
  }

  function clearSelection() {
    selectionState.active = false;
    selectionState.selectedIds.clear();
    selectionState.anchorId = '';
    clearNativeSelection();
    endSelectionDrag();
    closeMultiSelectBar();
    syncSelectionClasses();
  }

  function clearSelectedCards() {
    selectionState.selectedIds.clear();
    selectionState.anchorId = '';
    syncSelectionClasses();
  }

  function selectAllCards(scope = 'visible') {
    selectionState.active = true;
    const cards = scope === 'all' ? selectableCards() : visibleSelectableCards();
    cards.forEach(card => selectionState.selectedIds.add(card.dataset.selectableCard));
    selectionState.anchorId = cards.at(-1)?.dataset.selectableCard || selectionState.anchorId;
    syncSelectionClasses();
  }

  function toggleCardSelection(card, force) {
    if (!card?.dataset.selectableCard) return;
    const id = card.dataset.selectableCard;
    selectionState.active = true;
    if (force === true || (force === undefined && !selectionState.selectedIds.has(id))) {
      selectionState.selectedIds.add(id);
    } else if (force === false || selectionState.selectedIds.has(id)) {
      selectionState.selectedIds.delete(id);
    }
    selectionState.anchorId = id;
    syncSelectionClasses();
  }

  function selectRangeTo(card) {
    if (!card?.dataset.selectableCard) return;
    const cards = selectableCards();
    const anchor = selectionState.anchorId || card.dataset.selectableCard;
    const start = cards.findIndex(item => item.dataset.selectableCard === anchor);
    const end = cards.findIndex(item => item === card);
    if (start < 0 || end < 0) {
      toggleCardSelection(card, true);
      return;
    }
    selectionState.active = true;
    const [from, to] = start < end ? [start, end] : [end, start];
    cards.slice(from, to + 1).forEach(item => selectionState.selectedIds.add(item.dataset.selectableCard));
    selectionState.anchorId = card.dataset.selectableCard;
    syncSelectionClasses();
  }

  function syncSelectionClasses() {
    const active = selectionState.active;
    document.body.classList.toggle('selection-mode', active);
    selectableCards().forEach(card => {
      const id = card.dataset.selectableCard;
      card.classList.toggle('is-selected', selectionState.selectedIds.has(id));
      card.classList.toggle('is-context', selectionState.contextId === id);
      card.classList.toggle('is-multiselect', active);
      card.setAttribute('aria-selected', selectionState.selectedIds.has(id) ? 'true' : 'false');
    });
    if (active) renderMultiSelectBar();
    else closeMultiSelectBar();
  }

  function clearNativeSelection() {
    const selection = window.getSelection?.();
    if (selection && selection.rangeCount) selection.removeAllRanges();
  }

  function renderMultiSelectBar() {
    closeMultiSelectBar();
    const count = selectionState.selectedIds.size;
    const total = visibleSelectableCards().length;
    const countLabel = count ? `${count}</span> 已选择` : `${count}</span> 框选模式`;
    const mainRect = main.getBoundingClientRect();
    document.body.insertAdjacentHTML('beforeend', `
      <div class="multi-select-bar" role="toolbar" aria-label="多选操作" style="--selectbar-left:${Math.round(mainRect.left)}px; --selectbar-width:${Math.round(mainRect.width)}px;">
        <div class="multi-select-count"><span>${countLabel} <em>/ ${total}</em></div>
        <button type="button" data-multi-action="select-all">${navIcon('done')}全选</button>
        <button type="button" data-multi-action="clear">${navIcon('filter')}清空</button>
        <button type="button" data-multi-action="copy">${navIcon('fileText')}复制</button>
        <button type="button" data-multi-action="forward">${navIcon('external')}转发</button>
        <button type="button" data-multi-action="task">${navIcon('running')}添加任务</button>
        <button type="button" data-multi-action="export">${navIcon('download')}导出文档</button>
        <button class="danger" type="button" data-multi-action="delete">${navIcon('archive')}删除</button>
        <button class="ghost" type="button" data-multi-action="cancel">${closeIcon()}退出</button>
      </div>
    `);
  }

  function closeMultiSelectBar() {
    document.querySelector('.multi-select-bar')?.remove();
  }

  function beginSelectionDrag(event) {
    if (!selectionState.active || event.button !== 0 || targetElement(event.target)?.closest?.('.card-context-menu, .multi-select-bar, .profile-popover, .modal-backdrop')) return false;
    selectionState.dragActive = true;
    selectionState.dragMoved = false;
    selectionState.dragStartX = event.clientX;
    selectionState.dragStartY = event.clientY;
    selectionState.dragBaseIds = new Set(selectionState.selectedIds);
    selectionState.dragAdditive = event.shiftKey || event.ctrlKey || event.metaKey;
    clearNativeSelection();
    document.body.insertAdjacentHTML('beforeend', '<div class="selection-marquee" aria-hidden="true"></div>');
    return true;
  }

  function beginHoldSelection(event) {
    const card = selectionState.pressCard;
    if (card && !card.isConnected) return;
    selectionState.suppressNextClick = true;
    closeCardContextMenu();
    clearNativeSelection();
    selectionState.active = true;
    selectionState.selectedIds.clear();
    if (card?.dataset.selectableCard) {
      selectionState.selectedIds.add(card.dataset.selectableCard);
      selectionState.anchorId = card.dataset.selectableCard;
    } else {
      selectionState.anchorId = '';
    }
    syncSelectionClasses();
    beginSelectionDrag({
      ...event,
      button: 0,
      clientX: selectionState.pressX,
      clientY: selectionState.pressY,
      shiftKey: false,
      ctrlKey: false,
      metaKey: false,
      target: card || event.target
    });
  }

  function updateSelectionDrag(event) {
    if (!selectionState.dragActive) return;
    clearNativeSelection();
    const x1 = Math.min(selectionState.dragStartX, event.clientX);
    const y1 = Math.min(selectionState.dragStartY, event.clientY);
    const x2 = Math.max(selectionState.dragStartX, event.clientX);
    const y2 = Math.max(selectionState.dragStartY, event.clientY);
    const moved = x2 - x1 > 6 || y2 - y1 > 6;
    const marquee = document.querySelector('.selection-marquee');
    selectionState.dragMoved = selectionState.dragMoved || moved;
    if (!selectionState.dragMoved) return;
    if (marquee) {
      marquee.style.left = `${Math.round(x1)}px`;
      marquee.style.top = `${Math.round(y1)}px`;
      marquee.style.width = `${Math.round(x2 - x1)}px`;
      marquee.style.height = `${Math.round(y2 - y1)}px`;
      marquee.classList.add('active');
    }
    const next = selectionState.dragAdditive ? new Set(selectionState.dragBaseIds) : new Set();
    const area = { left: x1, top: y1, right: x2, bottom: y2 };
    selectableCards().forEach(card => {
      const rect = card.getBoundingClientRect();
      const hit = rect.right >= area.left && rect.left <= area.right && rect.bottom >= area.top && rect.top <= area.bottom;
      if (hit) next.add(card.dataset.selectableCard);
    });
    selectionState.selectedIds = next;
    syncSelectionClasses();
  }

  function endSelectionDrag() {
    if (!selectionState.dragActive) {
      document.querySelector('.selection-marquee')?.remove();
      return;
    }
    if (selectionState.dragMoved) selectionState.suppressNextClick = true;
    selectionState.dragActive = false;
    selectionState.dragMoved = false;
    selectionState.dragBaseIds = new Set();
    document.querySelector('.selection-marquee')?.remove();
  }

  function openCardContextMenu(card, x, y) {
    if (!card) return;
    refreshSelectableCards();
    closeCardContextMenu();
    setContextCard(card);
    document.body.insertAdjacentHTML('beforeend', cardContextMenu(card));
    const menu = document.querySelector('.card-context-menu');
    positionFloatingPanel(menu, x, y);
    requestAnimationFrame(() => menu?.classList.add('open'));
  }

  function closeCardContextMenu() {
    document.querySelector('.card-context-menu')?.remove();
    clearContextCard();
  }

  function cardContextMenu(card) {
    const title = escapeHtml(cardTitle(card));
    const groups = contextMenuItems(card);
    return `<section class="card-context-menu" role="menu" aria-label="卡片操作菜单">
      <div class="context-menu-title"><span>${title}</span><small>卡片操作</small></div>
      ${groups.map(group => `<div class="context-menu-group">${group.map(contextMenuItem).join('')}</div>`).join('')}
    </section>`;
  }

  function contextMenuItems(card) {
    const pinLabel = card.classList.contains('project-announcement') ? '编辑公告' : '置顶消息';
    return [
      [
        { action: 'copy', label: '复制', icon: 'fileText', shortcut: 'Ctrl C' },
        { action: 'react', label: '表情回复', icon: 'star', chevron: true },
        { action: 'reply', label: '回复', icon: 'notes' },
        { action: 'forward', label: '转发', icon: 'external' }
      ],
      [
        { action: 'topic', label: '创建话题', icon: 'groups' },
        { action: 'multi', label: '多选', icon: 'grid', shortcut: 'Shift' },
        { action: 'pin', label: pinLabel, icon: 'bell' },
        { action: 'link', label: '复制消息链接', icon: 'external' },
        { action: 'translate', label: '翻译', icon: 'library' }
      ],
      [
        { action: 'task', label: '添加任务', icon: 'running' },
        { action: 'export', label: '导出到文档', icon: 'download' },
        { action: 'apps', label: '快捷应用', icon: 'tools', chevron: true },
        { action: 'delete', label: '删除', icon: 'archive', danger: true }
      ]
    ];
  }

  function contextMenuItem(item) {
    return `<button class="context-menu-item ${item.danger ? 'danger' : ''}" type="button" role="menuitem" data-card-menu-action="${escapeHtml(item.action)}">
      <span class="context-menu-icon">${navIcon(item.icon)}</span>
      <span>${escapeHtml(item.label)}</span>
      ${item.shortcut ? `<kbd>${escapeHtml(item.shortcut)}</kbd>` : ''}
      ${item.chevron ? '<b>›</b>' : ''}
    </button>`;
  }

  function positionFloatingPanel(el, x, y) {
    if (!el) return;
    const gap = 8;
    const rect = el.getBoundingClientRect();
    const width = rect.width || 244;
    const height = rect.height || 360;
    const left = Math.max(gap, Math.min(x, window.innerWidth - width - gap));
    const top = Math.max(gap, Math.min(y, window.innerHeight - height - gap));
    el.style.left = `${Math.round(left)}px`;
    el.style.top = `${Math.round(top)}px`;
  }

  function applyCardMenuAction(action) {
    const card = cardById(selectionState.contextId);
    if (!card) {
      closeCardContextMenu();
      return;
    }
    if (action === 'multi') {
      closeCardContextMenu();
      toggleCardSelection(card, true);
      return;
    }
    const title = cardTitle(card);
    if (action === 'copy') copyText(title);
    if (action === 'link') copyText(`agenthub://card/${card.dataset.selectableCard}`);
    if (action === 'delete') card.classList.add('is-soft-hidden');
    card.classList.add('is-actioned');
    setTimeout(() => card.classList.remove('is-actioned'), 900);
    showToast(cardActionLabel(action, title));
    closeCardContextMenu();
  }

  function applyMultiSelectAction(action) {
    const cards = selectedCards();
    const count = cards.length;
    if (action === 'cancel') {
      clearSelection();
      return;
    }
    if (action === 'select-all') {
      selectAllCards('visible');
      return;
    }
    if (action === 'clear') {
      clearSelectedCards();
      return;
    }
    if (!count) {
      showToast('还没有选择卡片');
      return;
    }
    if (action === 'copy') copyText(cards.map(cardTitle).join('\n'));
    if (action === 'delete') {
      cards.forEach(card => card.classList.add('is-soft-hidden'));
      clearSelection();
    }
    showToast(multiActionLabel(action, count));
  }

  function cardActionLabel(action, title) {
    const labels = {
      copy: '已复制卡片内容',
      react: '已打开表情回复',
      reply: `正在回复 ${title}`,
      forward: '已加入转发队列',
      topic: '已创建话题草稿',
      pin: '已更新置顶',
      link: '已复制消息链接',
      translate: '已加入翻译队列',
      task: '已添加到任务草稿',
      export: '已导出到云文档草稿',
      apps: '已打开快捷应用',
      delete: '已标记删除'
    };
    return labels[action] || '操作已记录';
  }

  function multiActionLabel(action, count) {
    const labels = {
      copy: `已复制 ${count} 项`,
      forward: `已准备转发 ${count} 项`,
      task: `已为 ${count} 项创建任务草稿`,
      export: `已导出 ${count} 项到文档草稿`,
      delete: `已删除 ${count} 项`
    };
    return labels[action] || `已处理 ${count} 项`;
  }

  function copyText(text) {
    try {
      navigator.clipboard?.writeText?.(text)?.catch?.(() => {});
    } catch (error) {
      // Clipboard is optional in the local demo.
    }
  }

  function showToast(message) {
    document.querySelector('.demo-toast')?.remove();
    document.body.insertAdjacentHTML('beforeend', `<div class="demo-toast">${escapeHtml(message)}</div>`);
    const toast = document.querySelector('.demo-toast');
    requestAnimationFrame(() => toast?.classList.add('show'));
    setTimeout(() => toast?.classList.remove('show'), 1700);
    setTimeout(() => toast?.remove(), 2000);
  }

  function escapeHtml(value) {
    return String(value ?? '').replace(/[&<>"']/g, char => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[char]));
  }

  document.addEventListener('contextmenu', event => {
    const card = findSelectableCard(event.target);
    if (!card || isNestedInteractive(event.target, card)) return;
    event.preventDefault();
    closeProfilePopover();
    openCardContextMenu(card, event.clientX, event.clientY);
  });

  document.addEventListener('pointerdown', event => {
    if (event.button !== 0) return;
    const card = findSelectableCard(event.target);
    const surface = selectionSurface(event.target);
    if (!card && !surface) return;
    if (selectionState.active && !isNestedInteractive(event.target, card)) {
      beginSelectionDrag(event);
    }
    if (isNestedInteractive(event.target, card)) return;
    selectionState.pressCard = card;
    selectionState.pressX = event.clientX;
    selectionState.pressY = event.clientY;
    clearTimeout(selectionState.pressTimer);
    if (surface) clearNativeSelection();
    selectionState.pressTimer = setTimeout(() => {
      beginHoldSelection(event);
    }, 520);
  });

  document.addEventListener('selectstart', event => {
    if (!selectionState.active && !selectionState.pressTimer) return;
    const surface = selectionSurface(event.target);
    if (!surface) return;
    event.preventDefault();
    clearNativeSelection();
  }, true);

  document.addEventListener('pointermove', event => {
    if (selectionState.dragActive) {
      updateSelectionDrag(event);
      return;
    }
    if (!selectionState.pressTimer) return;
    const dx = Math.abs(event.clientX - selectionState.pressX);
    const dy = Math.abs(event.clientY - selectionState.pressY);
    if (selectionState.pressCard && (dx > 36 || dy > 36)) {
      clearTimeout(selectionState.pressTimer);
      selectionState.pressTimer = null;
      selectionState.pressCard = null;
    }
  });

  ['pointerup', 'pointercancel', 'pointerleave'].forEach(type => {
    document.addEventListener(type, () => {
      endSelectionDrag();
      clearTimeout(selectionState.pressTimer);
      selectionState.pressTimer = null;
      selectionState.pressCard = null;
    });
  });

  document.addEventListener('click', event => {
    const menuAction = event.target.closest?.('[data-card-menu-action]');
    if (menuAction) {
      event.preventDefault();
      event.stopImmediatePropagation();
      applyCardMenuAction(menuAction.dataset.cardMenuAction);
      return;
    }

    const multiAction = event.target.closest?.('[data-multi-action]');
    if (multiAction) {
      event.preventDefault();
      event.stopImmediatePropagation();
      applyMultiSelectAction(multiAction.dataset.multiAction);
      return;
    }

    if (selectionState.suppressNextClick) {
      selectionState.suppressNextClick = false;
      event.preventDefault();
      event.stopImmediatePropagation();
      return;
    }

    const card = findSelectableCard(event.target);
    const insideFloatingPanel = event.target.closest?.('.card-context-menu, .multi-select-bar');
    if (!insideFloatingPanel && document.querySelector('.card-context-menu')) {
      closeCardContextMenu();
    }

    if (!selectionState.active) return;
    if (card && !isNestedInteractive(event.target, card)) {
      event.preventDefault();
      event.stopImmediatePropagation();
      if (event.shiftKey) selectRangeTo(card);
      else toggleCardSelection(card);
      return;
    }
  }, true);

  document.addEventListener('keydown', event => {
    if (selectionState.active && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'a') {
      event.preventDefault();
      selectAllCards('visible');
      return;
    }
    if (selectionState.active && (event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'c') {
      event.preventDefault();
      applyMultiSelectAction('copy');
      return;
    }
    if (selectionState.active && (event.key === 'Delete' || event.key === 'Backspace')) {
      event.preventDefault();
      applyMultiSelectAction('delete');
      return;
    }
    if (event.key !== 'Escape') return;
    if (document.querySelector('.card-context-menu')) {
      event.preventDefault();
      closeCardContextMenu();
      return;
    }
    if (selectionState.active) {
      event.preventDefault();
      clearSelection();
    }
  });

  document.addEventListener('click', event => {
    const toggle = event.target.closest('.inspector-toggle-btn');
    if (!toggle) return;
    app.classList.remove('inspector-preview');
    setInspectorCollapsed(!app.classList.contains('inspector-collapsed'));
  });

  function beginInspectorResize(clientX) {
    inspectorWidth.resizing = true;
    updateInspectorResize(clientX);
    document.body.classList.add('is-resizing-inspector');
  }

  function updateInspectorResize(clientX) {
    if (!inspectorWidth.resizing) return;
    const nextWidth = window.innerWidth - clientX;
    if (nextWidth <= inspectorWidth.collapse) {
      setInspectorCollapsed(true);
      inspectorWidth.pending = inspectorWidth.min;
      return;
    }
    if (app.classList.contains('inspector-collapsed') && nextWidth < inspectorWidth.restore) return;
    setInspectorCollapsed(false);
    inspectorWidth.pending = clampInspectorWidth(nextWidth);
    if (inspectorWidth.raf) return;
    inspectorWidth.raf = requestAnimationFrame(() => {
      inspectorWidth.raf = 0;
      setInspectorWidth(inspectorWidth.pending);
    });
  }

  function endInspectorResize() {
    if (inspectorWidth.raf) {
      cancelAnimationFrame(inspectorWidth.raf);
      inspectorWidth.raf = 0;
      setInspectorWidth(inspectorWidth.pending);
    }
    inspectorWidth.resizing = false;
    inspectorWidth.input = '';
    document.body.classList.remove('is-resizing-inspector');
  }

  inspectorResizer?.addEventListener('pointerdown', event => {
    if (app.classList.contains('inspector-collapsed')) return;
    event.preventDefault();
    inspectorWidth.input = 'pointer';
    beginInspectorResize(event.clientX);
    inspectorResizer.setPointerCapture?.(event.pointerId);
  });

  document.addEventListener('pointermove', event => {
    updateInspectorResize(event.clientX);
  });

  document.addEventListener('pointerup', () => {
    endInspectorResize();
  });

  inspectorResizer?.addEventListener('mousedown', event => {
    if (inspectorWidth.input === 'pointer') return;
    if (app.classList.contains('inspector-collapsed')) return;
    event.preventDefault();
    inspectorWidth.input = 'mouse';
    beginInspectorResize(event.clientX);
  });

  document.addEventListener('mousemove', event => {
    updateInspectorResize(event.clientX);
  });

  document.addEventListener('mouseup', () => {
    endInspectorResize();
  });

  inspectorResizer?.addEventListener('keydown', event => {
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault();
    const step = event.shiftKey ? 40 : 16;
    const nextWidth = inspectorWidth.value + (event.key === 'ArrowLeft' ? step : -step);
    if (nextWidth <= inspectorWidth.collapse) {
      setInspectorCollapsed(true);
      return;
    }
    setInspectorCollapsed(false);
    setInspectorWidth(nextWidth);
  });

  document.addEventListener('click', event => {
    const toggle = event.target.closest('[data-run-toggle]');
    if (!toggle) return;
    const step = toggle.closest('[data-run-step]');
    if (!step) return;
    const open = !step.classList.contains('is-open');
    step.classList.toggle('is-open', open);
    toggle.setAttribute('aria-expanded', String(open));
  });

  document.addEventListener('click', event => {
    const closePreview = event.target.closest('[data-close-file-preview]');
    if (closePreview) {
      closeInspectorFilePreview();
      return;
    }

    const inspectorClose = event.target.closest('[data-inspector-close]');
    if (inspectorClose) {
      event.preventDefault();
      event.stopPropagation();
      closeInspectorFilePreview();
      app.classList.add('inspector-collapsed');
      return;
    }

    const inspectorMode = event.target.closest('[data-inspector-mode]');
    if (inspectorMode) {
      const mode = inspectorMode.dataset.inspectorMode;
      if (mode === 'overview') {
        closeInspectorFilePreview();
        return;
      }
      if (mode === 'browser') {
        openInspectorBrowserPreview();
        return;
      }
      if (mode === 'files') {
        openInspectorDeployDetail();
        return;
      }
    }

    const inspectorNew = event.target.closest('[data-inspector-new]');
    if (inspectorNew) {
      openInspectorBrowserPreview();
      return;
    }

    const browserPreview = event.target.closest('[data-inspector-browser]');
    if (browserPreview) {
      event.preventDefault();
      openInspectorBrowserPreview();
      return;
    }

    const refreshBrowserPreview = event.target.closest('[data-refresh-browser-preview]');
    if (refreshBrowserPreview) {
      const preview = inspector.querySelector('.browser-preview-page');
      preview?.classList.remove('is-refreshed');
      void preview?.offsetWidth;
      preview?.classList.add('is-refreshed');
      return;
    }

    const file = event.target.closest('[data-preview-file]');
    if (!file) return;
    event.preventDefault();
    document.querySelectorAll('[data-preview-file]').forEach(row => row.classList.toggle('is-open', row === file));
    openInspectorFilePreview(file.dataset.previewFile, file.dataset.previewType);
  });

  document.addEventListener('click', event => {
    const toggle = event.target.closest('.monitor-section-toggle');
    if (!toggle) return;
    const section = toggle.closest('.monitor-section');
    if (!section) return;
    const collapsed = section.classList.toggle('section-collapsed');
    const title = toggle.closest('.monitor-section-head')?.querySelector('span')?.textContent || '分区';
    const action = t(collapsed ? '展开' : '折叠');
    toggle.setAttribute('aria-expanded', String(!collapsed));
    toggle.setAttribute('aria-label', `${action} ${title}`);
    toggle.setAttribute('title', `${action} ${title}`);
  });

  document.addEventListener('keydown', event => {
    if (event.key === 'Escape') {
      closeProfilePopover();
      return;
    }

    if (event.key !== 'Enter' && event.key !== ' ') return;

    const profileTrigger = closestEventTarget(event, '[data-profile]');
    if (profileTrigger) {
      event.preventDefault();
      openProfilePopover(profileTrigger.dataset.profile, profileTrigger);
      return;
    }

    const keyboardTarget = event.target.closest?.('.rail-icon[data-page], .rail-theme, .sidebar-item[data-chat], .monitor-section-toggle');
    if (!keyboardTarget) return;
    event.preventDefault();
    keyboardTarget.click();
  });

  document.addEventListener('click', event => {
    const railTheme = event.target.closest('.rail-theme');
    if (!railTheme) return;
    const current = document.documentElement.getAttribute('data-theme') === 'dark' ? 'dark' : 'light';
    setDemoTheme(current === 'light' ? 'dark' : 'light');
  });

  document.addEventListener('click', event => {
    const action = closestEventTarget(event, '[data-profile-action]');
    if (action) {
      event.preventDefault();
      event.stopPropagation();
      const card = action.closest('.profile-popover');
      applyProfileAction(action.dataset.profileAction, card?.dataset.profileCard);
      return;
    }

    const profileTrigger = closestEventTarget(event, '[data-profile]');
    if (profileTrigger) {
      event.preventDefault();
      event.stopPropagation();
      openProfilePopover(profileTrigger.dataset.profile, profileTrigger);
      return;
    }

    if (!closestEventTarget(event, '.profile-popover')) closeProfilePopover();
  }, true);

  document.addEventListener('click', event => {
    const railIcon = event.target.closest?.('.rail-icon[data-page]');
    if (!railIcon || railIcon.classList.contains('rail-theme')) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    navigateRail(railIcon.dataset.page || 'chat');
  }, true);

  document.addEventListener('click', event => {
    const item = event.target.closest?.('.sidebar-item[data-chat]');
    if (!item) return;
    setActiveRail('chat');
    setActiveSidebar(item);
    renderChat(item.dataset.chat, 'messages');
  });

  document.addEventListener('click', event => {
    const openAddContact = event.target.closest('[data-open-add-contact]');
    if (openAddContact) {
      if (!document.querySelector('.modal-backdrop')) {
        document.body.insertAdjacentHTML('beforeend', addContactModal());
      }
      return;
    }

    const contactTab = event.target.closest('[data-contact-tab]');
    if (contactTab) {
      const modal = contactTab.closest('.contact-modal');
      modal.querySelectorAll('[data-contact-tab]').forEach(tab => tab.classList.toggle('active', tab === contactTab));
      modal.querySelector('[data-contact-panel]').innerHTML = contactInvitePanel(contactTab.dataset.contactTab || 'qr');
      return;
    }

    const copyInvite = event.target.closest('[data-copy-invite]');
    if (copyInvite) {
      copyInvite.textContent = t('已复制');
      return;
    }

    const closeModal = event.target.closest('[data-close-modal]');
    if (closeModal && (event.target === closeModal || event.target.closest('.modal-close'))) {
      closeModal.closest('.modal-backdrop')?.remove();
      return;
    }

    const dismissAnnouncement = event.target.closest('[data-dismiss-announcement]');
    if (dismissAnnouncement) {
      dismissedPins.add(currentChatId);
      dismissAnnouncement.closest('.pin-slot')?.setAttribute('hidden', '');
      dismissAnnouncement.closest('.pinned-announcement')?.remove();
      return;
    }

    const contactPane = event.target.closest('[data-contact-pane]');
    if (contactPane) {
      renderWorkbench('contacts', contactPane.dataset.contactPane || 'internal');
      return;
    }

    const runPane = event.target.closest('[data-run-pane]');
    if (runPane) {
      currentRunPane = runPane.dataset.runPane || 'owned';
      renderWorkbench('runs', currentRunPane);
      return;
    }

    const agentSelect = event.target.closest('[data-agent-select]');
    if (agentSelect) {
      currentAgentId = agentSelect.dataset.agentSelect || currentAgentId;
      renderAgentConfigPane();
      return;
    }

    const agentAdd = event.target.closest('[data-agent-add]');
    if (agentAdd) {
      addAgentConfig();
      return;
    }

    const agentSave = event.target.closest('[data-agent-save]');
    if (agentSave) {
      saveAgentConfig();
      return;
    }

    const agentDuplicate = event.target.closest('[data-agent-duplicate]');
    if (agentDuplicate) {
      duplicateAgentConfig();
      return;
    }

    const agentDelete = event.target.closest('[data-agent-delete]');
    if (agentDelete) {
      deleteAgentConfig();
      return;
    }

    const agentSkill = event.target.closest('[data-agent-skill]');
    if (agentSkill) {
      toggleAgentSkill(agentSkill.dataset.agentSkill);
      return;
    }

    const toolPermission = event.target.closest('[data-tool-permission]');
    if (toolPermission) {
      setToolPermission(toolPermission.dataset.toolPermission, toolPermission.dataset.permissionValue);
      return;
    }

    const marketInstall = event.target.closest('[data-market-install]');
    if (marketInstall) {
      installMarketAgent(
        marketInstall.dataset.marketInstall,
        marketInstall.dataset.marketDesc,
        marketInstall.dataset.marketTag
      );
      return;
    }

    const agentPane = event.target.closest('[data-agent-pane]');
    if (agentPane) {
      currentAgentPane = agentPane.dataset.agentPane || 'installed';
      renderWorkbench('agents', currentAgentPane);
      return;
    }

    const settingsPane = event.target.closest('[data-settings-pane]');
    if (settingsPane) {
      renderWorkbench('settings', settingsPane.dataset.settingsPane || 'appearance');
      return;
    }

    const settingSwitch = event.target.closest('.setting-switch');
    if (settingSwitch) {
      const active = !settingSwitch.classList.contains('active');
      settingSwitch.classList.toggle('active', active);
      settingSwitch.setAttribute('aria-checked', active ? 'true' : 'false');
      return;
    }

    const settingSegmentButton = event.target.closest('.setting-segment button');
    if (settingSegmentButton) {
      settingSegmentButton.closest('.setting-segment')?.querySelectorAll('button').forEach(button => button.classList.toggle('active', button === settingSegmentButton));
      return;
    }

    const tab = event.target.closest('.workspace-tab');
    const inlineProject = event.target.closest('[data-open-projects]');
    if (inlineProject) {
      const targetChat = inlineProject.dataset.openProjects || currentChatId;
      renderChat(targetChat, 'project');
      return;
    }
    if (!tab) return;
    const pane = tab.dataset.pane;
    if (pane === 'messages' || pane === 'docs' || pane === 'project') {
      renderChat(currentChatId, pane);
    } else if (pane === 'new') {
      showToast(t('新频道会在真实桌面端创建'));
    }
  });

  document.addEventListener('input', event => {
    const field = event.target.closest?.('[data-agent-field]');
    if (!field) return;
    setAgentField(field.dataset.agentField, field.value);
  });

  document.addEventListener('change', event => {
    const field = event.target.closest?.('[data-agent-field]');
    if (!field) return;
    setAgentField(field.dataset.agentField, field.value);
  });

  function clearDemoTourMarkers() {
    document.querySelectorAll('.demo-tour-focus').forEach(element => element.classList.remove('demo-tour-focus'));
  }

  function markDemoTour() {
    clearDemoTourMarkers();
  }

  function scrollDemoTourTarget(selector) {
    const target = document.querySelector(selector);
    if (!target) return;
    target.scrollIntoView({
      block: 'center',
      inline: 'nearest',
      behavior: demoTourReducedMotion ? 'auto' : 'smooth'
    });
  }

  function selectDemoTourChat(chatId, pane = 'messages') {
    setActiveRail('chat');
    const sidebarItem = document.querySelector(`.sidebar-item[data-chat="${chatId}"]`);
    setActiveSidebar(sidebarItem);
    renderChat(chatId, pane);
  }

  function showDemoTourWorkbench(page, pane) {
    setActiveRail(page);
    if (page === 'agents') currentAgentPane = pane || 'installed';
    if (page === 'runs') currentRunPane = pane || 'owned';
    renderWorkbench(page, pane);
  }

  const demoTourReducedMotion = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
  const demoTourSteps = [
    {
      run: () => selectDemoTourChat('builder', 'messages'),
      settle: () => markDemoTour('.sidebar-item[data-chat="builder"]', '.workspace-title', '.monitor-section')
    },
    {
      run: () => selectDemoTourChat('agent-collab', 'messages'),
      settle: () => {
        scrollDemoTourTarget('.agent-history-diff, .diff-card');
        markDemoTour('.sidebar-item[data-chat="agent-collab"]', '.agent-history-diff, .diff-card', '.workspace-title');
      }
    },
    {
      run: () => {
        selectDemoTourChat('builder', 'messages');
        openInspectorFilePreview('migrations/0007_chat_threads.sql', 'sql');
      },
      settle: () => markDemoTour('[data-inspector-mode="files"]', '.readonly-editor')
    },
    {
      run: () => {
        selectDemoTourChat('deployer', 'messages');
        openInspectorBrowserPreview();
      },
      settle: () => markDemoTour('[data-inspector-mode="browser"]', '.browser-preview-pane', '.sidebar-item[data-chat="deployer"]')
    },
    {
      run: () => selectDemoTourChat('project-ai', 'project'),
      settle: () => markDemoTour('.sidebar-item[data-chat="project-ai"]', '.project-overview, .embedded-project-grid', '.workspace-tab.project-tab')
    },
    {
      run: () => showDemoTourWorkbench('runs', 'owned'),
      settle: () => markDemoTour('.rail-icon[data-page="runs"]', '.run-row, .run-session-card, .metric-card')
    },
    {
      run: () => showDemoTourWorkbench('agents', 'market'),
      settle: () => markDemoTour('.rail-icon[data-page="agents"]', '.market-card, .market-list-row, .agent-detail')
    },
    {
      run: () => {
        selectDemoTourChat('reviewer', 'messages');
        scrollDemoTourTarget('.approval-card, .diff-card');
      },
      settle: () => markDemoTour('.sidebar-item[data-chat="reviewer"]', '.approval-card, .diff-card', '.monitor-section')
    }
  ];

  let demoTourIndex = 0;
  let demoTourTimer = 0;
  let demoTourPaused = false;
  let demoTourResumeTimer = 0;

  function scheduleDemoTour(delay) {
    window.clearTimeout(demoTourTimer);
    demoTourTimer = window.setTimeout(playDemoTourStep, delay);
  }

  function playDemoTourStep() {
    if (demoTourPaused || document.hidden) {
      scheduleDemoTour(1200);
      return;
    }
    const step = demoTourSteps[demoTourIndex % demoTourSteps.length];
    demoTourIndex += 1;
    step.run();
    window.setTimeout(step.settle, demoTourReducedMotion ? 40 : 620);
    scheduleDemoTour(demoTourReducedMotion ? 2200 : 4600);
  }

  function pauseDemoTour() {
    demoTourPaused = true;
    clearDemoTourMarkers();
    window.clearTimeout(demoTourResumeTimer);
    demoTourResumeTimer = window.setTimeout(() => {
      demoTourPaused = false;
      scheduleDemoTour(800);
    }, 18000);
  }

  ['pointerdown', 'keydown', 'wheel', 'input'].forEach(type => {
    document.addEventListener(type, event => {
      if (!event.isTrusted) return;
      pauseDemoTour();
    }, { passive: true, capture: true });
  });

  document.addEventListener('visibilitychange', () => {
    if (document.hidden) {
      clearDemoTourMarkers();
      return;
    }
    scheduleDemoTour(1400);
  });

  renderChat('builder', 'messages');
  applyLocale();
  if (!demoTourReducedMotion) scheduleDemoTour(1800);
});
