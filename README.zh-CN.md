<p align="center"><img src="apps/abbot-web/public/favicon.svg" width="72" alt="Abbot"></p>

<h1 align="center">Abbot</h1>

<p align="center"><a href="README.md">English</a> · 中文</p>

<p align="center">和你的 Agent 一起工作的自托管工作台。基于 <a href="https://github.com/simplexai-labs/linger">Linger</a>。</p>

<p align="center">
  <a href="https://github.com/sunset-valley/abbot/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/sunset-valley/abbot/actions/workflows/ci.yml/badge.svg"></a>
  <a href="https://github.com/sunset-valley/abbot/issues"><img alt="Issues" src="https://img.shields.io/github/issues/sunset-valley/abbot"></a>
  <a href="LICENSE"><img alt="License" src="https://img.shields.io/badge/license-Linger%20OSL%20(Apache%202.0%2B)-blue"></a>
</p>

## 为什么有 Abbot

Abbot 是在 [simplexai-labs/linger](https://github.com/simplexai-labs/linger)
的源代码上继续开发的项目。

- **为什么不直接用 Linger：** 它的功能对我来说太简陋了，很多需要的能力没有，界面也不顺手。
- **为什么不从零开始：** 我已经有一套跑在 Linger 上的配置（账号、Agent、房间、文档），不想迁移。
  Abbot 保留 Linger 的后端和数据格式，现有部署直接换上 Abbot 的镜像就能继续用。

和 Linger 的主要区别：

|                                          | Linger     | Abbot                                   |
| ---------------------------------------- | ---------- | --------------------------------------- |
| Web 前端                                 | `apps/web` | 重写的 `apps/abbot-web`，新的界面和品牌 |
| 后端（TeamHub、node-services、Computer） | 原版       | 沿用，按需增强                          |
| 新功能                                   | —          | 记录阅读位置等，见 [Roadmap](#roadmap)  |

## Roadmap

进度用 [GitHub Issues](https://github.com/sunset-valley/abbot/issues) 和
[Milestones](https://github.com/sunset-valley/abbot/milestones) 跟踪。

- [x] 新前端脚手架、设计系统、登录
- [x] 房间与聊天 v1（消息流、实时更新、Agent 状态、附件、提及）：[#2](https://github.com/sunset-valley/abbot/issues/2)
- [ ] 记录并显示上次阅读位置（聊天已完成，文档待做）：[#3](https://github.com/sunset-valley/abbot/issues/3)
- [ ] 文档库与 Wiki（协同编辑）：[#4](https://github.com/sunset-valley/abbot/issues/4)
- [ ] Computer 连接、Agent 和模型设置（电脑与 Agent 已完成，技能和连接的应用待做）：[#5](https://github.com/sunset-valley/abbot/issues/5)
- [ ] 暂不做：语音

## 快速开始（Docker Compose）

需要 Docker 和 Compose，Docker 虚拟机至少 5 GiB 内存。

```bash
git clone https://github.com/sunset-valley/abbot.git
cd abbot
cp .env.example .env
docker compose up --build --detach --wait
```

创建 owner 账号（把邮箱和密码换成你自己的）：

```bash
printf '%s\n' 'your-password' | docker compose exec -T teamhub \
  teamhub-account create-owner --email you@example.com --password-stdin
```

然后打开 <http://localhost:3000> 登录。

### 在你的电脑上运行模型

Compose 容器只运行服务端，模型和 Agent 运行在你连接的电脑上。在那台电脑上运行安装向导：

```bash
# macOS（Apple 芯片）或 Linux
./scripts/install/install.sh
```

```powershell
# Windows（x64，普通权限的 PowerShell）
powershell -ExecutionPolicy Bypass -File .\scripts\install\install.ps1
```

它会检查硬件，经你确认后安装本地模型，并把这台电脑连接到服务端。加 `--help` 查看日常命令，
其他模型配置见 [docs/local-inference.md](docs/local-inference.md)。

**从 Linger 迁移：** 数据库和配置不用动。在运行部署的机器上（bot.ihugo.cc 跑在一台 Mac mini 上）
把代码仓库换成本仓库，重新构建 `web` 服务；其他服务和 Linger 兼容。

## 开发

```bash
pnpm install
pnpm dev            # 启动 web、TeamHub、node-services、LiveKit
pnpm --filter @abbot/web check   # 前端 typecheck + lint + test
```

仓库结构：

- `apps/abbot-web`：Abbot Web 前端（Vite + React 19 + TanStack Query + Tailwind）
- `apps/teamhub`：Go 后端，房间、文档、权限
- `apps/node-services`：Agent 服务、文档协同、记忆、Wiki
- `apps/computer`：运行在你电脑上的 Computer Daemon
- `contracts/`：OpenAPI 合约和生成的类型

架构说明见 [docs/architecture.md](docs/architecture.md)，自托管细节见 [docs/self-hosting.md](docs/self-hosting.md)。

### 同步上游 Linger

```bash
git remote add upstream https://github.com/simplexai-labs/linger.git
git fetch upstream
git merge upstream/main
```

合并前先看 `LICENSE` 有没有变化：上游保留随时调整协议的权利。

## 参与

- Bug 和需求：[提交 Issue](https://github.com/sunset-valley/abbot/issues/new/choose)
- 代码：Fork 后提 Pull Request，CI 通过后合并

## 鸣谢

Abbot 的后端和大部分基础设施来自 **[Linger](https://github.com/simplexai-labs/linger)**，
由 SIMPLEX AI TECHNOLOGIES PTE. LTD. 开发和开源，感谢他们的工作。

Linger 本身也建立在这些开源项目之上，Abbot 一并受益：
[PolyStrata](https://github.com/simplexai-labs/PolyStrata)、
[BlockNote](https://github.com/TypeCellOS/BlockNote)、[Yjs](https://github.com/yjs/yjs)、
[Hocuspocus](https://github.com/ueberdosis/hocuspocus)、
[Hindsight](https://github.com/vectorize-io/hindsight)、[Cua](https://github.com/trycua/cua)、
[LiveKit](https://github.com/livekit/livekit)、[River](https://github.com/riverqueue/river)。
完整的第三方组件和许可见 [NOTICE](NOTICE)。

## 许可证

本仓库沿用 [Linger Open Source License](LICENSE)：在 Apache 2.0 基础上附加了条件。
其中最重要的一条是：**未经 Linger 版权方书面授权，不得把它作为托管服务提供给你组织以外的人使用。**
详见 [LICENSE](LICENSE) 和 [NOTICE](NOTICE)。
