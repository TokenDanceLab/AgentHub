export type Language = "en" | "zh";

export interface Dictionary {
  htmlLang: string;

  seo: {
    titleDefault: string;
    titleTemplate: string;
    description: string;
    keywords: string;
    ogTitle: string;
    ogDescription: string;
    jsonLdDescription: string;
  };

  nav: {
    home: string;
    features: string;
    docs: string;
    github: string;
    getStarted: string;
    menuOpen: string;
    menuClose: string;
    githubLabel: string;
    openApp: string;
  };

  hero: {
    eyebrow: string;
    headingLine1: string;
    headingLine2: string;
    subhead: string;
    ctaPrimary: string;
    ctaMobile: string;
    ctaOnline: string;
    ctaSecondary: string;
    trustBadge: string;
  };

  features: {
    sectionLabel: string;
    sectionHeading: string;
    sectionSubhead: string;
    groups: { label: string; cards: { title: string; description: string }[] }[];
  };

  howItWorks: {
    sectionLabel: string;
    sectionHeading: string;
    steps: { title: string; description: string }[];
  };

  ctaBanner: {
    heading: string;
    subhead: string;
    button: string;
    starUs: string;
  };

  footer: {
    columns: { title: string; links: { label: string; href: string; comingSoon?: boolean }[] }[];
    comingSoonBadge: string;
    copyright: string;
  };

  notFound: {
    heading: string;
    description: string;
    button: string;
  };

  about: {
    title: string;
    intro: string;
    missionTitle: string;
    missionBody: string;
    openSourceTitle: string;
    openSourceBodyBeforeLink: string;
    openSourceBodyBetween: string;
    openSourceBodyAfter: string;
    builtByTitle: string;
    builtByBody: string;
    getInvolvedTitle: string;
    getInvolvedBody: string;
    githubButton: string;
    docsButton: string;
  };

  docs: {
    documentation: string;
    groupTitles: Record<string, string>;
    pageLabels: Record<string, string>;
    githubRepo: string;
    previous: string;
    next: string;
  };

  connectAgent: {
    heading: string;
    subhead: string;
    downloadNative: string;
    downloadMobile: string;
    tryWebClient: string;
    supportedAgents: string;
    claudeCodeDesc: string;
    codexDesc: string;
    openCodeDesc: string;
    nativeAppDesc: string;
    mobileAppDesc: string;
    webAppDesc: string;
  };

}

const zh: Dictionary = {
  htmlLang: "zh",

  seo: {
    titleDefault: "AgentHub | 多智能体协作平台",
    titleTemplate: "%s | AgentHub",
    description:
      "AgentHub 是开源的多智能体协作平台。把 Claude Code、Codex、OpenCode 放进同一个桌面工作台，用来写代码、审查 diff、整理文档和推进复杂任务。",
    keywords: "AgentHub, AI Agent, 桌面应用, Claude Code, Codex, OpenCode, 开源, 多智能体, MCP, AI 助手",
    ogTitle: "AgentHub | 多智能体协作平台",
    ogDescription: "AgentHub 是开源的多智能体协作平台，Claude Code、Codex、OpenCode 在同一个桌面协同工作。",
    jsonLdDescription:
      "开源的多智能体协作平台。Claude Code、Codex、OpenCode 和自定义集成在同一个工作台中处理任务、diff、审批和记录。",
  },

  nav: {
    home: "AgentHub",
    features: "功能",
    docs: "文档",
    github: "GitHub",
    getStarted: "下载",
    menuOpen: "打开导航菜单",
    menuClose: "关闭导航菜单",
    githubLabel: "GitHub",
    openApp: "安装指南",
  },

  hero: {
    eyebrow: "多智能体协作平台",
    headingLine1: "让 Agent 们帮你",
    headingLine2: "从想法到实现",
    subhead: "把 Codex、Claude Code、OpenCode 放进同一个协作空间\n日常工作，项目推进，都可以交给 Agent 一起完成。",
    ctaPrimary: "下载 Windows 版",
    ctaMobile: "下载手机版",
    ctaOnline: "本地安装",
    ctaSecondary: "阅读文档",
    trustBadge: "Apache 2.0 开源",
  },

  features: {
    sectionLabel: "功能",
    sectionHeading: "一站式 AI 开发协作",
    sectionSubhead:
      "把多智能体对话、代码审查、文件变更和审批放在同一个工作台里。",
    groups: [
      {
        label: "核心功能",
        cards: [
          { title: "智能体档案", description: "创建档案，一键发布" },
          { title: "智能体团队", description: "多 Agent 协作编排" },
          { title: "通讯录与好友", description: "社交图谱与关系管理" },
          { title: "Skill & MCP", description: "自动发现与绑定管理" },
          { title: "模型目录", description: "配置模型服务与本地 Agent" },
          { title: "执行目标", description: "通过授权的 Edge 本地执行" },
        ],
      },
      {
        label: "扩展能力",
        cards: [
          { title: "云文档", description: "规划中的文档协作集成" },
          { title: "飞书/Lark", description: "开发中的卡片与 H5 协作入口" },
          { title: "实时通知", description: "消息推送与状态触达" },
        ],
      },
    ],
  },

  howItWorks: {
    sectionLabel: "架构概览",
    sectionHeading: "五层协同架构",
    steps: [
      {
        title: "统一工作台",
        description:
          "桌面端和网页端提供协作界面，移动端仍处于开发预览阶段。",
      },
      {
        title: "云端协作服务",
        description:
          "TokenDance Account 统一登录，管理联系人、会话与智能体团队。",
      },
      {
        title: "本地执行服务",
        description:
          "在授权的工作区运行 Agent，并记录执行过程。",
      },
      {
        title: "Agent 集成",
        description:
          "通过 Edge adapter 接入受支持的 CLI Agent。",
      },
      {
        title: "类型化事件与审批门禁",
        description:
          "流式执行笔录，diff 证据链、类型化决策与可审计的审批检查点。",
      },
    ],
  },

  ctaBanner: {
    heading: "用 AgentHub 组织你的 Agent 工作台",
    subhead: "开源 · Apache 2.0",
    button: "在 GitHub 上开始使用",
    starUs: "在 GitHub 上关注我们",
  },

  footer: {
    columns: [
      {
        title: "AgentHub",
        links: [
          { label: "功能", href: "/#features" },
          { label: "文档", href: "/docs" },
          { label: "GitHub", href: "https://github.com/TokenDanceLab/AgentHub" },
          { label: "更新日志", href: "/docs/changelog" },
          { label: "协议", href: "https://www.apache.org/licenses/LICENSE-2.0" },
          { label: "关于", href: "/about" },
          { label: "联系", href: "mailto:contact@tokendancelab.com" },
        ],
      },
    ],
    comingSoonBadge: "即将推出",
    copyright: "© 2026 TokenDanceLab",
  },

  notFound: {
    heading: "页面未找到",
    description: "访问的页面不存在或已移动。",
    button: "返回首页",
  },

  about: {
    title: "关于 AgentHub",
    intro:
      "AgentHub 是开源的多智能体工程工作台，让人与 AI Agent 在本地、Web 和团队入口中协同完成软件开发。",
    missionTitle: "使命",
    missionBody:
      "AI Agent 可以参与软件任务，但任务、上下文、diff、审批和记录都需要在清晰的协作界面中管理。",
    openSourceTitle: "开源",
    openSourceBodyBeforeLink: "AgentHub 采用 ",
    openSourceBodyBetween: " 协议开源，源代码在 ",
    openSourceBodyAfter: " 开放获取。欢迎贡献、提交 Issue 和参与讨论。",
    builtByTitle: "TokenDanceLab",
    builtByBody:
      "AgentHub 由 TokenDanceLab 开发和维护，面向本地 Agent、团队协作和可审查的工程工作流。",
    getInvolvedTitle: "参与",
    getInvolvedBody: "在 GitHub 上关注项目、提交反馈或贡献代码。",
    githubButton: "GitHub",
    docsButton: "文档",
  },

  docs: {
    documentation: "文档",
    groupTitles: {
      "Getting Started": "快速入门",
      "Core Concepts": "核心概念",
      Project: "项目",
    },
    pageLabels: {
      index: "欢迎",
      quickstart: "快速上手",
      architecture: "系统架构",
      adapters: "Agent 集成",
      feishu: "飞书/Lark 集成",
      comparison: "对比分析",
      changelog: "更新日志",
    },
    githubRepo: "GitHub 仓库",
    previous: "上一页",
    next: "下一页",
  },

  connectAgent: {
    heading: "连接 Agent",
    subhead: "下载桌面应用，或了解网页工作台如何与本地环境协同工作。",
    downloadNative: "下载桌面版",
    downloadMobile: "下载安卓版",
    tryWebClient: "查看安装指南",
    supportedAgents: "支持的 Agent",
    claudeCodeDesc: "Claude Code CLI，适合较长的代码任务",
    codexDesc: "OpenAI Codex CLI，适合快速原型与测试",
    openCodeDesc: "OpenCode CLI，开源编程 Agent",
    nativeAppDesc: "桌面客户端支持原生通知与离线使用",
    mobileAppDesc: "Android 客户端处于开发预览阶段，功能覆盖见产品状态页。",
    webAppDesc: "通过本地开发环境体验 Web 客户端；原托管应用已下线。",
  },

};

const en: Dictionary = {
  htmlLang: "en",

  seo: {
    titleDefault: "AgentHub | Multi-Agent Collaboration Platform",
    titleTemplate: "%s | AgentHub",
    description:
      "AgentHub is an open-source multi-agent collaboration platform for running Claude Code, Codex, OpenCode, and other CLI agents in one desktop workbench.",
    keywords: "AgentHub, AI Agent, desktop, Claude Code, Codex, OpenCode, open source, multi-agent, MCP",
    ogTitle: "AgentHub | Multi-Agent Collaboration Platform",
    ogDescription: "Open-source multi-agent collaboration platform. Claude Code, Codex, and OpenCode work together on one desktop.",
    jsonLdDescription:
      "Open-source multi-agent collaboration platform for tasks, diffs, approvals, and records across Claude Code, Codex, OpenCode, and custom integrations.",
  },

  nav: {
    home: "AgentHub",
    features: "Features",
    docs: "Docs",
    github: "GitHub",
    getStarted: "Download",
    menuOpen: "Open menu",
    menuClose: "Close menu",
    githubLabel: "GitHub",
    openApp: "Installation guide",
  },

  hero: {
    eyebrow: "Multi-Agent Collaboration Platform",
    headingLine1: "Your AI agents, working together",
    headingLine2: "Idea to implementation",
    subhead: "Bring Codex, Claude Code, and OpenCode into one workspace.\nDaily work and project delivery, all handled by agents together.",
    ctaPrimary: "Download for Windows",
    ctaMobile: "Download Mobile",
    ctaOnline: "Local setup",
    ctaSecondary: "Read the Docs",
    trustBadge: "Apache 2.0 Open Source",
  },

  features: {
    sectionLabel: "Features",
    sectionHeading: "One workspace for agent-driven development",
    sectionSubhead:
      "AgentHub keeps agent chat, code review, file changes, and approvals in one workbench.",
    groups: [
      {
        label: "Core Features",
        cards: [
          { title: "Agent Profiles", description: "Create and publish agents" },
          { title: "Agent Teams", description: "Multi-agent orchestration" },
          { title: "Contacts", description: "Social graph management" },
          { title: "Skill & MCP", description: "Auto-discovery and binding" },
          { title: "Model Catalog", description: "Configure model providers and local agents" },
          { title: "Execution", description: "Local execution through an authorized Edge" },
        ],
      },
      {
        label: "Extensions",
        cards: [
          { title: "Cloud Docs", description: "Planned document collaboration integration" },
          { title: "Feishu/Lark", description: "Cards and H5 collaboration in development" },
          { title: "Notifications", description: "Push and status updates" },
        ],
      },
    ],
  },

  howItWorks: {
    sectionLabel: "Architecture",
    sectionHeading: "Five-layer architecture",
    steps: [
      {
        title: "Unified Workbench",
        description: "Desktop and Web provide collaboration surfaces; Mobile remains a development preview.",
      },
      {
        title: "Cloud Collaboration Service",
        description: "TokenDance Account sign-in, plus contacts, conversations, and agent teams.",
      },
      {
        title: "Local Execution Service",
        description: "Runs agents in authorized workspaces and records their execution.",
      },
      {
        title: "Agent Integrations",
        description: "Connect supported CLI agents through Edge adapters.",
      },
      {
        title: "Typed Events & Approval Gates",
        description: "Streaming transcripts with diff evidence, typed decisions, and auditable approval checkpoints.",
      },
    ],
  },

  ctaBanner: {
    heading: "Organize your agent workbench with AgentHub",
    subhead: "Open source · Apache 2.0",
    button: "Get Started on GitHub",
    starUs: "Star us on GitHub",
  },

  footer: {
    columns: [
      {
        title: "AgentHub",
        links: [
          { label: "Features", href: "/#features" },
          { label: "Docs", href: "/docs" },
          { label: "GitHub", href: "https://github.com/TokenDanceLab/AgentHub" },
          { label: "Changelog", href: "/docs/changelog" },
          { label: "License", href: "https://www.apache.org/licenses/LICENSE-2.0" },
          { label: "About", href: "/about" },
          { label: "Contact", href: "mailto:contact@tokendancelab.com" },
        ],
      },
    ],
    comingSoonBadge: "Soon",
    copyright: "© 2026 TokenDanceLab",
  },

  notFound: {
    heading: "Page not found",
    description: "The page you are looking for does not exist or has been moved.",
    button: "Back to Home",
  },

  about: {
    title: "About AgentHub",
    intro:
      "AgentHub is an open-source multi-agent engineering workspace for local agents, Web collaboration, and team entry points.",
    missionTitle: "Mission",
    missionBody:
      "AI agents can take on software tasks, but context, diffs, approvals, and records still need a clear collaboration surface.",
    openSourceTitle: "Open Source",
    openSourceBodyBeforeLink: "AgentHub is ",
    openSourceBodyBetween: " licensed. Source code is available on ",
    openSourceBodyAfter: ". Contributions, issues, and discussions are welcome.",
    builtByTitle: "TokenDanceLab",
    builtByBody:
      "AgentHub is developed and maintained by TokenDanceLab for local agents, team workflows, and reviewable engineering work.",
    getInvolvedTitle: "Get Involved",
    getInvolvedBody: "Star the project on GitHub, submit feedback, or contribute code.",
    githubButton: "GitHub",
    docsButton: "Documentation",
  },

  docs: {
    documentation: "Documentation",
    groupTitles: {
      "Getting Started": "Getting Started",
      "Core Concepts": "Core Concepts",
      Project: "Project",
    },
    pageLabels: {
      index: "Welcome",
      quickstart: "Quickstart",
      architecture: "Architecture",
      adapters: "Agent Integrations",
      feishu: "Feishu/Lark Integration",
      comparison: "Comparison",
      changelog: "Changelog",
    },
    githubRepo: "GitHub Repository",
    previous: "Previous",
    next: "Next",
  },

  connectAgent: {
    heading: "Connect Your Agent",
    subhead: "Download the desktop app, or explore how the Web workspace works together with your local environment.",
    downloadNative: "Download the desktop app",
    downloadMobile: "Download Android",
    tryWebClient: "Installation guide",
    supportedAgents: "Supported Agents",
    claudeCodeDesc: "Claude Code CLI for longer coding tasks",
    codexDesc: "OpenAI Codex CLI for quick prototypes and tests",
    openCodeDesc: "OpenCode CLI, an open-source coding agent",
    nativeAppDesc: "Native desktop client with notifications and offline support",
    mobileAppDesc: "The Android client is a development preview. See Product Status for its current scope.",
    webAppDesc: "Explore the Web client in a local development setup; the hosted app has been retired.",
  },

};

export const dictionaries: Record<Language, Dictionary> = { "zh": zh, "en": en };

export function getDictionary(lang: Language): Dictionary {
  return dictionaries[lang] ?? dictionaries["zh"];
}
