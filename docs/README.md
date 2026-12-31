# AgentHub 文档

> 何时读：首次进入仓库查找某类行为、接口或流程的权威文档时读。

## 运行工作台

- [下载、离线演示与源码开发](developer-quickstart.md) · [English quickstart](developer-quickstart.en.md)
- [GitHub Releases](https://github.com/TokenDanceLab/agenthub/releases) 提供各版本制品、校验值和当版使用说明。

## 查阅当前行为

从[运行架构](architecture.md)了解一次任务经过哪些模块。下表中的文档随主干代码更新。使用发行包时，按对应标签查看同版本文档。

| 问题 | 权威文档 |
|---|---|
| 哪些状态写入 SQLite，重启时怎样恢复？ | [本地数据与崩溃恢复](architecture/storage.md) |
| 改动何时需要重新检查，交付中断后怎么办？ | [修订与 Git 交付](architecture/delivery.md) |
| 窗口能调用什么，草稿如何恢复？ | [浏览器与桌面宿主](architecture/desktop.md) |
| 如何配对、发起请求、接收事件和补读输出？ | [本机 HTTP 与 SSE](reference/local-api.md) |
| 如何接入运行器、协商续接与处理权限？ | [Harness Profile 与 ACP](reference/harnesses.md) |

## 参与开发

[贡献指南](../CONTRIBUTING.md)说明如何选择改动和提交 PR。[AGENTS.md](../AGENTS.md) 是人类与 Coding Agent 共用的规则入口。[llms.txt](../llms.txt) 提供可直接读取的文档索引。

- [路线图](../ROADMAP.md)记录未完成的目标。[RFC 索引](rfcs/README.md)区分讨论中的提案与已冻结的设计快照。[决策记录](decisions.md)保留当时的取舍。
- [验证映射](governance/verifier-map.md)列出检查命令与 CI 对应关系。[CI 与发布](architecture/deployment-and-ci.md)说明合入和发布流程。
- 涉及漏洞时按[安全策略](../SECURITY.md)私下报告。
