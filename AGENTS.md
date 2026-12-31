# Agent 指南

工程知识与任务导航统一由 [Agent Wiki](docs/agent-wiki/wiki/index.md) 维护。
处理仓库任务前，读取该索引并按任务进入相关来源；已有明确来源入口时可直接读取。

## 产品方向

- 本分支产品全称 `OpenSurge for fnOS`，中文简称「OpenSurge 飞牛版」，应用中心短名称 `OpenSurge`。宿主机称「NAS 本机」，网关称「OpenSurge 网关」。
- 飞牛版以 Docker 和 FPK 交付，由 Web 控制台管理 IPv4 旁路由。网卡由 fnOS 管理，DHCP 由主路由提供。飞牛专属行为以 [移植说明](docs/fnos-port/DESIGN.md) 和 [使用手册](docs/fnos-port/FPK-USER-GUIDE.md) 为准。
- 保留上游 `OpenSurge for Mac` 专属界面、文档、发布流程和版权信息。共享界面按平台区分文案，不修改 API 标识、MAC 地址或用户命名。

## 协作与分支处理

改动转移到其他分支并提交后，核对目标提交确实包含对应内容，再清理源工作区中
同一任务遗留的已跟踪改动、未跟踪文件和构建产物；逐文件限定范围，保留其他任务内容。
无法确认已保存的内容先保留可恢复副本。收尾检查源工作区的 `git status`，说明残留及原因。
Issue、PR 标题使用描述性标题，不加 `[codex]` 前缀。

## 本文件维护

Agent 依据已确认的产品方向与协作约定维护本文件；这些约定或 Wiki 入口变化时更新。
领域契约、实现细节、验证方法和任务导航维护在 Agent Wiki。
