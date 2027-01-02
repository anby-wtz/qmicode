# QmiCode 轻量的通用Agent框架

## 1. 快速开始

克隆仓库后，需要进行编译：

```bash
go build -o qmicode
```

然后将当前目录设置为`PATH`环境变量，即可使用：

Linux/MacOS:

```bash
echo "export PATH=$PATH:$(pwd)" >> ~/.bashrc
source ~/.bashrc
```

Windows:

搜索环境变量，进入环境变量设置界面，将当前目录添加到PATH中。

第一次运行前，应当运行如下命令安装通用Agent：

```bash
qmicode install
```

然后进入qmicode shell：

```bash
qmicode
```

将会看到：

```plain
$ qmicode 
Load Default Model Failed: no default model set. Please Set You Model By `/setmodel`
Load Default Safe Config Failed: no default safe config set.
Real Environment and Need Confirm Tool Call will be Set.

(Agent: general, Model: , Usage: 0) > 
```

通过`/setmodel`命令设置模型，可以直接输入`/setmodel <name> <BaseURL> <ApiKey> <ModelName>`，也可以只输入`/setmodel`进入交互式设置界面。交互式界面会依次询问模型名称、BaseURL、API Key和模型ID等信息。

如果需要，可以通过`/setsafe`设置安全配置，以限制Agent的危险操作。目前可以决定是否在工具调用前询问。可以直接输入`/setsafe y`或`/setsafe n`，也可以只输入`/setsafe`进入交互式设置界面。

设置模型完成后，可以输入提示词，让AI进行操作。需要注意的是，目前shell模式下，提示词需要在单行内结束，暂不支持换行，且不能以`/`开头，否则会被识别为命令而无法发送给AI。

在QmiCode中，Usage显示代表的是上下文用量，而不是整个会话以来的总用量。用户需要根据模型实际支持上下文长度大小进行手动压缩。压缩命令为`/compact`

可以通过`/rensess`重命名会话、`/newsess`新建会话、`/lssess`列出所有会话、`/lsess`加载会话等，其他斜杠命令见第5章。需要注意的是，在Windows下，重命名会话时，会话名中不能包含空格等Windows不允许的特殊字符。

## 2. 命令行参数

无参数运行时，程序默认进入 OpenAI 模式的 shell。全局标志包括帮助标志和版本标志，分别为`-h`、`--help`和`--version`。输入`qmicode --help`可以查看全部命令，输入某个命令后跟`--help`可以查看该命令的参数说明。

各子命令的功能如下：

| 命令 | 说明 |
| --- | --- |
| `qmicode shell` | 进入 OpenAI 模式的 shell |
| `qmicode chatgpt`、`qmicode codex` | 进入 ChatGPT 模式的 shell，二者等价 |
| `qmicode install` | 安装通用 Agent，并尝试为当前登录 shell 注册补全 |
| `qmicode gui` | 启动图形界面 |
| `qmicode oauth <provider>` | 进行服务商登录授权，当前仅支持`chatgpt` |
| `qmicode stat [YYYY-MM-DD]` | 统计全部会话的 Token 用量；带日期时只统计该日期及之后的消息 |
| `qmicode completion [<shell>]` | 显示 shell 补全的激活命令 |

`install` 只为 Bash、Zsh 和 Fish 注册补全。注册失败时，程序只打印警告，不影响 Agent 的安装。也可以手动运行`qmicode completion --install`把激活行写入对应初始化文件；不带`--install`时，程序只打印激活命令供手动粘贴。Windows 下暂不支持 shell 补全。

## 3. 介绍

目前市面上有很多Agent框架，如Claude Code、Codex、OpenCode等。然而，这些框架有如下几个问题：

- 多由脚本语言编写，启动和使用时开销大；
- 工具耦合在框架中，无法方便的管理；
- 对LLM的要求往往写在一个Markdown文件中，无法分别放置；
- 框架配置耦合在项目工作目录；
- 花里胡哨的功能太多，反而影响核心功能；

QmiCode旨在解决这些问题。它使用Go语言编写，启动和运行时开销小；工具以Lua脚本方式动态加载，便于管理。没有花里胡哨的功能。

QmiCode提供一套简单的shell命令行和一套GUI桌面界面，便于使用。

QmiCode的关键哲学在于：

- 框架配置与项目工作目录分离；
- 系统提示词、工具定义等上下文资源高度可插拔。

### 3.1 框架配置与项目工作目录分离

主流的Agent框架将配置文件放在项目工作目录中，例如`.claude`、`.codex`、`.opencode`等。这带来了项目配置耦合、仓库不干净的问题。仓库的目的是存放项目代码，而不是配置信息。

QmiCode采用`<config_dir>/agents`来组织Agent配置，用户可以创建多个Agent进行使用，而不会把配置信息留在项目中。这一设计的好处在于，第一，仓库干净，不会因为换用其他工具而留下不属于项目的隐藏目录。第二，配置与项目解耦，同一个 Agent 可以跨项目复用，切换项目时不用重新配置。第三，团队里有人用 Claude Code、有人用 QmiCode 时，不会在仓库里为工具配置产生冲突。

主流开发框架认为，将配置放在项目目录中是合理的，因为这便于进行团队合作。但QmiCode认为，框架配置与代码仓库是两个不同的概念，应该分开管理。面对团队协作的需要，应当通过拷贝或共享Agent实现，而不是将配置信息混入代码仓库。

### 3.2 系统提示词、工具定义等上下文资源高度可插拔

QmiCode将系统提示词、工具定义等上下文资源高度可插拔，通过Agent进行管理。用户可以轻松地替换或扩展这些资源。

对于系统提示词，在Agent目录下的sysprompt目录中进行组织。例如：

```plain
sysprompt/
├── 01-Identity.md
├── 02-Requirements.md
└── 03-Constraints.md
```

对于工具定义，在tools目录中使用Lua脚本进行定义，以进行组织。例如：

```plain
tools/
├── fileops.lua
├── bash.lua
└── skill.lua
```

### 3.3 子Agent

主流Agent框架通过工具支持子Agent，但QmiCode不实现直接的子Agent功能。这是出于子Agent并不提供新能力，反而增加成本的考虑。父代理通常会在子代理完工之后审查甚至返工，效率提升反而不明显。在多项研究中，发现子代理的能力提升有限，但会增加成本。

> 参考：Cognition《Don't Build Multi-Agents》；arXiv《When Are Parallel Subagents Effective for Coding?》；arXiv《When Sub-Agents Work in Parallel》；arXiv《What Do Additional Agents Buy?》；Nature Machine Intelligence《Capable language models can outgrow the benefits of collaboration》

QmiCode可能会在后期的版本更新中，通过Agent利用Bash工具主动调用qmicode cli实现子Agent功能。由于将其直接放入内置工具缺乏实际意义，因此不直接实现。通过这种方式，一是避免了复杂的实现，二是可以避免Agent在没有要求的情况下滥用子代理。

## 4. Agent配置

Agent配置需要在qmicode的Agent配置目录中进行配置。配置目录通常为`~/.config/qmicode/agents`或`%USERPROFILE%\.config\qmicode\agents`。在该目录下，用户可以创建多个Agent进行使用。

### 4.1 Agent目录结构

QmiCode的全局配置目录为`~/.config/qmicode`。Windows上的配置目录为`%USERPROFILE%\.config\qmicode`。Agent、模型配置和会话都保存在该目录下：

```plain
~/.config/qmicode/
├── agents/        # 全部Agent配置
├── models/        # 模型配置，每个模型一个yaml文件
├── sessions/      # 会话，每个会话一个json文件
└── config.yaml    # 全局配置，记录默认模型与安全配置
```

ChatGPT模式的登录凭据与设置文件也保存在该目录下，详见第6章。

每个Agent对应`agents`目录下的一个子目录，目录名即Agent名。`qmicode install`命令会安装一个名为general的默认Agent。Agent目录的内部结构如下：

```plain
<agent_name>/
├── sysprompt/     # 系统提示词目录
├── cptprompt/     # 压缩提示词目录
├── tools/         # Lua工具脚本目录
├── skills/        # Skill目录
└── mcp.yaml       # MCP配置文件
```

其中sysprompt、cptprompt和tools三个目录必须存在，否则Agent加载失败。skills目录和mcp.yaml是可选的，缺失时对应功能不可用。

### 4.2 系统提示词组织

系统提示词保存在sysprompt目录中，由多个Markdown文件组织而成。Agent加载时，系统按文件名的字典序读取目录中的全部`.md`文件，忽略子目录，依次拼接文件内容，将结果作为系统提示词。压缩提示词的组织方式相同，保存在cptprompt目录中，在`/compact`压缩上下文时使用。

拼接顺序由文件名的字典序决定，因此可以通过为文件名添加数字前缀来控制提示词的组织顺序。例如：

```plain
sysprompt/
├── 01-Identity.md
├── 02-Requirements.md
└── 03-Constraints.md
```

通过`/lagent`切换Agent后，系统提示词与压缩提示词随新Agent重新加载。

### 4.3 工具定义

QmiCode使用Lua脚本定义工具。工具的Lua脚本定义于Agent目录的`tools`子目录中。详见[luatool.md](docs/luatool.md)。一个脚本可以定义多个工具，系统在Agent启动时统一加载，工具随即可供模型调用。

用户可以自行编写Lua脚本扩展工具。在QmiCode提供的general Agent下，已经内置了文件操作、终端和Skill工具，它们分别定义于fileops.lua、bash.lua和skill.lua三个脚本中。

### 4.4 Skill

Skill是面向特定任务类型的领域指令集合。Skill保存在Agent目录的skills目录中，每个Skill对应一个子目录，子目录名即Skill名：

```plain
skills/
└── <skill-name>/
    ├── SKILL.md
    └── ...          # 其他附带资源，例如references目录下的参考资料
```

附带资源可以放在Skill子目录中，SKILL.md的正文可以用相对路径引用它们。

SKILL.md由YAML frontmatter和正文组成。skill.lua仅识别frontmatter中的name和description两个顶层字段，二者均为必填，其他字段会被忽略。正文是Skill的完整内容。通用模板如下：

```markdown
---
name: <skill-name>
description: <一句话说明该技能的用途与适用场景>
---

# <技能标题>

<正文：描述该类任务的操作步骤与规则>
```

Agent平时只看到各Skill的名称与描述，任务与某个Skill匹配时才会加载其完整正文。因此description应当准确说明技能的用途与适用场景。

Skill功能完全由skill.lua实现，QmiCode框架本身不提供任何Skill支持，Skill的发现、解析与加载全部由skill.lua完成。因此，在自定义Agent中使用Skill时，必须将skill.lua复制到该Agent的tools目录中，否则Agent无法发现与加载任何Skill。

### 4.5 MCP

每个Agent可以在其目录下的mcp.yaml中配置MCP服务器。`qmicode install`会从general Agent的mcp.yaml.example复制生成mcp.yaml。该文件不存在时，系统视为该Agent未配置MCP，加载时直接跳过。

MCP分为远端与本地两类。远端MCP提供Streamable HTTP端点。本地MCP由系统以子进程方式启动，工作目录为Agent目录。配置格式如下：

```yaml
remote:
  - name: example
    endpoint: https://example.com/mcp
    headers:
      Authorization: Bearer <token>
local:
  - name: mylocal
    cmd: ./mymcp
    args:
      - arg1
      - arg2
```

远端MCP的`headers`字段用于为全部HTTP请求附加自定义请求头，例如`Authorization`。该字段只对远端MCP生效，本地MCP不使用请求头。

Agent启动或切换时，系统连接全部已配置的MCP服务器，并将其工具注册到Agent中。这些工具与Lua工具一样可供模型调用。

## 5. 斜杠命令

在shell中输入以`/`开头的内容会被识别为命令。需要参数的命令既可以把参数写在命令名之后，也可以只输入命令名进入交互式追问，缺失的参数会依次交互式补齐。无参数命令收到后置参数时拒绝执行并显示用法。可用的斜杠命令如下：

| 命令 | 功能 |
| --- | --- |
| /setmodel <name> <BaseURL> <ApiKey> <ModelName> | 录入新模型信息并保存，设为默认模型。只提供前若干个参数时，缺失字段依次交互式补齐 |
| /lmodel <name> | 按名加载已有模型并设为默认。ChatGPT模式下使用`/lmodel <modelID> [effort]`从远端列表切换模型 |
| /lsmodel | 列出全部已保存的模型 |
| /shmodel | 显示当前模型信息 |
| /rmmodel <name> | 删除指定模型，自动切换到列表中的第一个模型 |
| /setsafe <y\|n> | 设置工具调用前是否需要确认，接受`y`、`yes`、`n`和`no` |
| /shsafe | 显示当前安全配置 |
| /compact | 压缩当前上下文 |
| /shsess | 显示当前会话名 |
| /lssess | 列出全部会话，标记当前会话 |
| /lsess <name> | 加载指定会话并重绘历史 |
| /rensess <newName> | 重命名当前会话 |
| /newsess | 新建会话 |
| /undo | 撤销最近一轮对话 |
| /lagent <name> | 按名切换Agent |
| /lsagent | 列出全部Agent，标记当前Agent |
| /setrt <openai\|responses> | 设置运行时 |
| /attimg <path>... | 为下一条消息附加一个或多个图片文件 |
| /exit、/quit | 退出qmicode |
| /debugshsess | 调试命令，打印会话消息摘要 |

补充说明如下：

- 命令补全：输入时按下Tab键，系统列出与已输入前缀匹配的全部命令；输入命令名后继续补全时，系统按命令提供 Agent 名、模型名或会话名等候选。
- 后置参数：带空格的参数需要用单引号或双引号包裹，例如`/rensess 'my session'`。引号未闭合时程序报告错误且不执行命令。
- 未知命令：以`/`开头但不匹配任何命令的输入，系统显示未知命令提示。
- 会话保存：系统在每轮对话结束后自动保存会话。
- /undo：当前对话回退到最后一条用户消息之前，该用户消息及其后的回复不再参与后续对话。
- /attimg：一次可以附加多个图片路径，也可以连续多次使用以附加多张图片，发送消息后附件列表清空。
- /setrt：可以设置`openai`和`responses`两个运行时，分别对应`chat/completions` API和`responses` API。 后者支持在工具调用时读取图片。

## 6. ChatGPT订阅支持

QmiCode支持直接使用ChatGPT账号订阅作为模型来源，无需配置API Key。入口命令为`qmicode chatgpt`和`qmicode codex`，二者等价，均进入ChatGPT模式。

首次使用前需要完成登录授权。运行如下命令：

```bash
qmicode oauth chatgpt
```

命令运行后，程序输出一个授权URL。在浏览器中打开该URL并登录ChatGPT账号，即可完成授权。凭据保存在`~/.config/qmicode/chatgpt_auth.json`中，Windows上的路径为`%USERPROFILE%\.config\qmicode\chatgpt_auth.json`。

首次进入ChatGPT模式时，程序拉取账号可用的模型列表，显示各模型的ID、名称、上下文长度、是否支持图片和可用的推理强度档位，用户从中选择模型与档位。选择结果保存在`~/.config/qmicode/chatgpt.yaml`中。

ChatGPT模式与默认模式的差异如下：

- 模型管理：模型来自账号的远端列表，不保存在本地。该模式下/setmodel、/lsmodel和/rmmodel不可用，/lmodel用于从远端列表重新选择模型，可以直接输入`/lmodel <modelID> [effort]`。
- 模型信息：/shmodel显示运行时类型、服务端点、当前模型、推理强度和账号邮箱。
- 输入限制：部分模型只接受文本输入。选中此类模型时程序会给出提示，向其发送附加图片会被API拒绝。

未登录或登录过期时，程序显示未登录错误，重新运行`qmicode oauth chatgpt`即可。

## 7. 统计

QmiCode会在每个对话文件的每条AI的消息上进行Token统计，包括缓存输入、输入和输出Token的量，以及模型ID。

使用`qmicode stat`命令可以看到所有会话的总的统计结果，以及每个模型ID对应的总的统计结果。
