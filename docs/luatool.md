# QmiCode Lua工具

QmiCode使用Lua脚本定义工具。工具的Lua脚本定义于Agent目录的`tools`子目录中。

一个Lua脚本可以定义多个工具，每个工具用一个table表示。本文介绍文件约定、工具定义结构、回调函数协议与内置API。

## 1. 文件约定

系统对tools目录中脚本的加载规则如下：

- 系统只加载目录中的`.lua`文件，不带`.lua`扩展名的文件会被忽略。
- 每个脚本必须定义一个全局`tools`表，其形式为数组，每个元素是一个工具定义。
- 同一脚本中的多个工具共享同一个Lua状态，可以共享局部函数与数据。
- 工具名在同一文件内和同一Agent的不同文件间都必须唯一，否则Agent加载失败。

## 2. 工具定义

工具定义是一个table，各字段如下：

| 字段 | 类型 | 必选 | 说明 |
| --- | --- | --- | --- |
| name | string | 是 | 工具名，在Agent内唯一 |
| description | string | 是 | 工具描述，随工具定义传给模型 |
| parameters | table | 是 | JSON Schema格式的参数定义，转换为函数定义传给模型 |
| pre_msg | function | 是 | 工具执行前的回调函数 |
| exec | function | 是 | 工具执行函数 |

一个完整的定义示例如下：

```lua
tools = {
    {
        name = "Echo",
        description = "Echo the input text back.",
        parameters = {
            type = "object",
            properties = {
                text = {
                    type = "string",
                    description = "The text to echo."
                }
            },
            required = { "text" }
        },
        pre_msg = function(args)
            return "Echoing: " .. (args.text or "")
        end,
        exec = function(args)
            local text = args.text or ""
            return text, text, nil
        end
    }
}
```

## 3. 回调函数协议

### 3.1 pre_msg

pre_msg接收一个参数args，即工具调用的参数表，返回一个字符串。返回值在工具执行前显示给用户。用户通过`/setsafe`开启工具调用前确认后，可以在此阶段取消本次工具调用。取消后工具不执行，模型收到内容为`Human Aborted`的工具结果。

### 3.2 exec

exec接收一个参数args，即工具调用的参数表，依次返回三个值：

1. 返回给模型的执行结果，系统将其作为工具消息写入会话；
2. 显示给用户的执行结果；
3. 错误对象，返回nil表示无错误，返回非nil值时系统按字符串创建错误，模型收到错误形式的结果。

## 4. 内置API

系统在加载脚本时注入如下全局变量与函数：

| 名称 | 类型 | 说明 |
| --- | --- | --- |
| SCRIPT_PATH | string | 当前脚本文件的完整路径 |
| exec_with_timeout | function | 执行子进程，带超时控制 |
| qmi_is_interrupted | function | 查询当前工具调用是否被中断 |
| qmi_list_files | function | 递归列出目录中的文件 |
| get_os_info | function | 获取系统信息 |

### 4.1 SCRIPT_PATH

SCRIPT_PATH是一个字符串变量，值为当前脚本文件的完整路径。脚本可以据此定位相对于自身的资源文件。Skill工具就是通过它从脚本路径推导出skills目录的。

### 4.2 exec_with_timeout

exec_with_timeout执行一个子进程，依次返回标准输出、错误输出、是否超时、错误信息四个值。调用形式如下：

```lua
local stdout, stderr, timeouted, err = exec_with_timeout(timeout, name, args)
```

- timeout：数值，超时时间，单位为秒。
- name：字符串，程序名或路径。
- args：table，参数数组，元素必须是字符串。

超时时系统终止整个进程树，并将timeouted置为true。该函数也响应用户中断：用户中断当前对话时，子进程随之终止。

### 4.3 qmi_is_interrupted

qmi_is_interrupted返回一个布尔值，表示当前工具调用是否已被用户中断。Lua虚拟机无法从外部强制中止，脚本可以在长循环中调用该函数协作式响应中断，提前退出。

### 4.4 qmi_list_files

qmi_list_files递归列出指定目录下的普通文件，返回文件列表与错误信息两个值。调用形式如下：

```lua
local files, err = qmi_list_files(root, limit)
```

- root：字符串，要扫描的目录路径。
- limit：数值，最多返回的文件数，小于或等于0时使用默认上限1000。

函数返回相对路径，以`/`分隔，并跳过隐藏文件与隐藏目录，即路径中任一级以`.`开头的条目。

### 4.5 get_os_info

get_os_info返回一个table，包含os与arch两个字段，分别表示操作系统类型与CPU架构。

## 5. 加载时机与错误处理

系统在Agent启动或切换时加载tools目录中的全部Lua脚本。任一脚本加载失败时，整个Agent加载失败，系统显示错误信息。
