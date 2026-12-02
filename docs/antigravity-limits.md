# Antigravity (agy) 使用限制与红线

调研日期:2026-11-30。agy 版本 1.5.x。默认按个人 Google AI 订阅(consumer plan)讨论,具体是 Pro 还是 Ultra 还未确认。

证据分级:
- **[官方]** antigravity.google 上的 Terms、FAQ、Plans 原文。
- **[回复]** discuss.ai.google.dev 论坛,或官方仓库 `google-antigravity/antigravity-cli` 中的回复。回复者语气像 Google 支持人员,但页面不显示身份,口径也前后矛盾。其中最有分量的是 manirajc:官方仓库的 Collaborator,也是该 issue 的 assignee。
- **[社区]** 用户自述或博客转述,Google 未证实。

## 1. 官方条款

- **Terms 第 6 条** [官方]:禁止在 Google 以外的产品中使用本服务,也禁止通过第三方软件访问本服务。条款举的例子是 "OpenClaw with Antigravity OAuth",定性为违约。后果是可能暂停或终止 "Antigravity and/or Gemini CLI accounts"。
- **FAQ:第三方软件** [官方]:点名 Claude Code、OpenClaw、OpenCode,说明这属于违反 ToS,可导致账号暂停或终止。官方推荐第三方 agent 改用 Gemini Enterprise 或 AI Studio API key。
- **FAQ:无头模式** [官方]:`agy -p` 的定位是直接脚本和 CI。以下两种做法在 consumer plan 下 "not supported":
  - 把 agy 包进第三方 coding agent 或应用;
  - 自动轮换账号。

  FAQ 原文用的是 "not supported",不是 "violation"。把它解读为"禁止、会被封",来自下面的回复。
- **Plans** [官方]:
  - Free 和 AI Plus 按周刷新配额,并有周限额。
  - Pro 每 5 小时刷新,直到达到周上限。
  - Ultra 每 5 小时刷新,周上限最高。
  - 官方没有公布具体数字。限额按 agent 实际工作量计算,用途是防滥用,Google 可随时调整。
  - Workspace 账号拿不到 Pro/Ultra 限额。
  - 不能用 BYOK 提额。
  - Pro/Ultra 超出部分可以用 AI credits 支付。

## 2. 回复口径 [回复]

| 日期 | 出处 | 要点 |
| --- | --- | --- |
| 9/25 | 论坛 184829 | 把 `agy -p` 包成 MCP server 给第三方 agent 用:不允许,可能导致封号。自己的本地脚本属于正常用法。Pro 配额只能用在 IDE 和 agy 本身。 |
| 9/30 | 论坛 185992 | 本地单用户把未修改的 agy 当子进程调用:可以。条件是不提取 token、只有一个人用、没有无人值守的高频轮询。(之后的回复推翻了这个口径) |
| 10/28 | 论坛 190756 | 手动跑本地脚本:可以。事件驱动的 daemon、轮询循环、出错时自动触发:consumer plan 不支持,可能触发反滥用锁号。 |
| 11/9 | 论坛 199021 | 由别家 AI 工具启动的脚本去调 `agy -p`:不行,违反第 6 条,可能被自动封号。 |
| 11/12 | GitHub #1493 (manirajc) | 人直接驱动的 ACP 客户端:可以。把 `agy acp` 或 `agy -p` 当第三方 harness 的后台 worker:不行。个人用途没有豁免;只是 spawn 子进程、不碰 token 也算违规。会话里的权限规则和 auto-accept 不影响判定。 |
| 11/12 | 论坛 199753 | 把 `antigravity-acp` 作为 model provider 放进第三方 harness(Oh My Pi):不允许。`--dangerously-skip-permissions` 和 wrapper 脚本都不合规。 |
| 11/12–13 | 论坛 199748、199882 | 每个账号只有一次申诉机会,48–72 小时出结果,没有邮件通知,通过后重新登录即恢复。高频无人值守循环会触发反滥用。官方客户端内置的 subagent 完全支持。 |
| 11/16 | 论坛 200697 | 判定标准是"由哪个应用发起并编排会话"。Codex 或 Claude Code 通过 ACP 或 `-p` 把子任务委派给 agy:即使每步都有人审批,也不行。 |
| 11/17 | 论坛 201524 | 人发起、阶段固定的本地脚本:可以。在流水线里串入别家 AI 喂给 `agy -p`:属于第三方多 agent harness,禁止。 |

这些回复里有一处明显矛盾:9/30 说 Claude Code spawn agy 可以,11/9 起改口为不行。10–11 月之后的口径一直是"不行"。

## 3. 封号案例 [社区]

- **199882(11/12,AI Pro)**:用户只跑了大约 10 条只读的 `agy -p`,一部分从 Mac 上的脚本发起,一部分**经由 Claude Code 发起**,结果被封:`403 This service has been disabled in this account for violation of Terms of Service`。没有看到恢复记录。这个案例说明量很小也会被封,和 Abbot 的情况最接近。
- **199748(11/12,Ultra)**:只用官方 CLI,用自己的脚本定时、批量跑 `agy -p` 审图片和视频。被封,同样是 403。
- **antigravity-auth #74、oh-my-pi #19303(11/14 起)**:通过第三方 OAuth 插件或 harness 接入。被封后官方 agy 也一起不能用。#74 的作者两个账号申诉后恢复。
- **172309(6/23)**:一批只用 IDE 或 CLI 的用户同时被封,1–2 天后自动解封,没有任何说明。看起来是误判。
- **整个 Google 账号被停用(11/28,Noah)**:据博客转述,Google 后来承认是误判,原因与 Antigravity 无关。Google 的说法是 Antigravity 封禁不影响账号的其他服务,但社区里仍有人担心会波及整个账号。

## 4. 红线

**官方条款明确禁止 [官方]**
1. 用第三方软件、OAuth 插件或代理访问服务,包括提取或转发 token。条款点名了 OpenClaw、OpenCode、Claude Code。

**FAQ 写的是 "not supported",回复一致解读为禁止并会封号 [官方 + 回复]**

2. 把 `agy`(`-p` 或 `acp`)包进第三方 coding agent 或应用,作为后端或 worker 使用。个人用途没有豁免,只 spawn 子进程也算。
3. 自动轮换或切换多个账号。

**回复明确说不行 [回复]**

4. 别家 AI(Claude Code、Codex 等)启动、委派或驱动 agy。每步都有人审批也不行。实际封号案例见 199882。
5. 把 `agy -p` 包成 MCP server,或做成第三方 harness 的 model provider。
6. 无人值守的调用:daemon、事件驱动、轮询、定时任务。批量越大风险越高。
7. 使用 `--dangerously-skip-permissions` 或 wrapper 脚本,转发 OAuth 回调。

**灰色地带**

8. 自己写脚本定时批量跑 `agy -p`(见 199748)。
9. 同一台机器上同时运行多个付费账号。只有博客转述,我们没有核实。
10. 非编辑器类的 ACP 客户端:T3 Code 被点名允许,其余没有定论。

**明确允许**

- 交互式使用 IDE 或 `agy`,包括在 tmux 里运行,以及官方客户端内置的 subagent。
- 由人直接驱动的 ACP 编辑器,例如 Zed、JetBrains、Xcode。
- 由人发起、流程固定的本地脚本或 CI 调用 `agy -p`。
- 需要自动化或接入第三方工具时,改用 AI Studio API key、Vertex 或 Gemini Enterprise。agy 可能支持通过 settings 里的 `modelProvider: gemini` 和 `GEMINI_API_KEY` 走 API key,但这只是博客转述,本机 `agy --help` 里没有找到。

**相关开关**:把 AI Credit Overages 设为 Never,超出配额时直接停,不会自动扣费。来自论坛 190756 的回复,本机未核实:
- `~/.gemini/config/config.json` 中 `"useAiCredits": false`
- `~/.gemini/antigravity-cli/settings.json` 中 `"useG1Credits": false`

## 5. 对照 Abbot

> 2026-12-02 更新:agy provider 在主人知情并接受风险后重新加入,改走 ACP。下面的表格是 11 月旧实现(`agy -p`)时的分析,保留作参考。现状:每个 turn 启动一次 `agy acp --disable-telemetry --agent abbot`;botd 自己的 `abbot` agent 只开放 read_file、write_file、edit_file、search_web,不接任何 MCP;agy turn 一次只跑一个,间隔 15–45 秒;收到 ToS 403 后暂停全部 agy turn 一小时;librarian 不能用 agy agent;routine 最短间隔 1 分钟,连续出错 3 次自动暂停。agent 之间 `@` 仍然可以唤醒 agy agent(红线 4、6 依旧存在)。

旧实现中,Abbot 的 agy provider(`server/internal/botd/provider/agy.go`)由 botd 接收服务器派发的 turn,然后 spawn 下面的命令:

```
agy -p --output-format stream-json --mode accept-edits --conversation … --settings …
```

prompt 里会注入我们自己的 system prompt、历史和记忆,并注册 bot-browser、bot 两个 MCP 给 agy 用。

| Abbot 行为 | 对应红线 | 风险 |
| --- | --- | --- |
| Web 和 Slack 应用把 `agy -p` 当作后端 provider 调用 | 2(FAQ 写明的 "wrapping agy inside … applications";#1493 明确说没有个人豁免) | **高**。这就是 Abbot 架构本身 |
| Claude 或 Codex agent 在房间里 `@` agy agent,自动触发 agy turn(`dispatch.go` 中的 `routeAgentMentions`,最多 5 跳) | 4、6 | **高**。行为和 199882 的封号案例几乎一样 |
| 主人把 agy agent 设为 librarian:`WikiTick` 每 30 秒检查一次,房间空闲 10 分钟或积累 50 条消息就自动运行(`dispatch/wiki.go`,模型 `gemini-3.8-flash-medium`) | 6 | **高**。需要主人主动选择 agy agent 才会触发 |
| 主人在 DM 里直接给 agy agent 发消息 | 接近"人发起",但仍然经过第三方应用和注入的 prompt | 中偏高 |
| `--mode accept-edits` 加上 `--settings` 预先放行工具 | #1493 认为权限规则本身不是问题 | 低 |
| agy 使用我们提供的 MCP 工具 | 没有条款禁止 agy 使用 MCP | 低 |
| 单账号,跑在本地 Mac mini 上 | 不涉及账号轮换或账号池 | 低 |

任务板目前只有设计(`docs/design.md`),代码里还没有。如果以后实现,任务自动唤醒 agy agent 也会命中红线 4 和 6。

**结论**:按 2026-11 的官方 FAQ 和回复口径,用个人订阅驱动 Abbot 的 agy provider 本身就在违规区。最容易被抓的两处是 agent 之间互相 `@`,以及 librarian 自动任务。封号的后果:
- 每个账号只有一次申诉机会,再犯即永久封禁(社区说法);
- 被停的不只是 Antigravity,可能连同 Gemini CLI 一起。

## 6. 可选做法(待定)

1. **改走 API key 或 Vertex**:agy provider 不再使用订阅 OAuth,改为按量计费。这和 Abbot "不做 BYOK、只用订阅"的定位冲突。
2. **保留订阅,但收紧使用范围**:禁止 agy agent 当 librarian;agent 之间的 `@` 不能唤醒 agy agent;在 Settings 里给 agy 加风险提示。这样仍然不合规(第三方应用包装),只是去掉了最明显的信号。
3. **移除 agy provider**:订阅只用于 IDE 和终端里的交互式使用。

据博客转述,Logan Kilpatrick 提到 12/2 会 "take the first step",有人猜测是放开订阅在其他 harness 里使用。目前没有证实,在官方正式放开之前不应依赖。

## 来源

- https://antigravity.google/terms
- https://antigravity.google/docs/faq/
- https://antigravity.google/docs/plans/
- 论坛:[184829](https://discuss.ai.google.dev/t/184829)、[185992](https://discuss.ai.google.dev/t/185992)、[190756](https://discuss.ai.google.dev/t/190756)、[199021](https://discuss.ai.google.dev/t/199021)、[199748](https://discuss.ai.google.dev/t/199748)、[199753](https://discuss.ai.google.dev/t/199753)、[199882](https://discuss.ai.google.dev/t/199882)、[200697](https://discuss.ai.google.dev/t/200697)、[201524](https://discuss.ai.google.dev/t/201524)、[172309](https://discuss.ai.google.dev/t/172309)
- https://github.com/google-antigravity/antigravity-cli/issues/1493
- https://github.com/cortexkit/antigravity-auth/issues/74
- https://github.com/can1357/oh-my-pi/issues/19303
- 博客:[flaviocopes](https://flaviocopes.com/google-ai-account-bans/)、[convika](https://convika.com/blog/antigravity-cli-agy-p-terms-suspension/)、[layer3labs](https://www.layer3labs.io/guides/antigravity-third-party-tools-ban)、[note.com](https://note.com/blue_pen5805/n/n7bb9fc1045cc?hl=en)
