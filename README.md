# Plugin-based Execution System

Plugin-based Execution System 是一个用 Go 实现的插件化执行系统。主程序会发现独立的插件可执行文件，通过
stdin/stdout 上的 JSON 协议和插件通信，并把每次执行整理成结构化结果。

每个插件都运行在独立进程里。插件 panic、卡住、非零退出、输出非法 JSON 或输出过大时，主程序会把这些情况分类成可读的错误结果，自己继续运行。

```text
Go >= 1.20
运行时第三方依赖: 无
开发工具: gofmt, go vet, go test, 可选 staticcheck
```

## Features

- **可执行文件插件**：插件是 `plugins/bin/` 下的独立二进制或脚本。
- **极简公共 SDK**：插件作者只需要使用 `pkg/pluginapi` 中的元信息、协议类型和 `pluginapi.Serve`。
- **自动发现**：主程序扫描插件目录，对每个可执行文件执行 `meta` 探测。
- **插件状态管理**：支持 `ENABLED`、`DISABLED`、`ERROR`、`UNSATISFIED`。
- **持久化启停状态**：禁用列表写入 `.pbes/state.json`，使用文件锁、临时文件和 rename 做原子保存。
- **进程级隔离**：插件崩溃不会带崩主程序。
- **超时控制**：每次执行都使用 `exec.CommandContext`，超时后由操作系统终止子进程。
- **结构化结果**：执行结果包含状态、耗时、输出、错误类型、错误信息和必要的 stderr 尾部。
- **单插件与批量执行**：支持执行单个插件，也支持按依赖顺序执行所有可用插件。
- **热加载**：`pbes shell` 使用标准库轮询 watcher 监听 `plugins/bin/`，插件变更后自动 reload。
- **依赖图**：插件可以声明依赖和 semver 约束，依赖不可用时会被标记为 `UNSATISFIED`。
- **跨语言插件**：任何能读写 stdin/stdout JSON 的可执行文件都可以接入，例如 Go、Python、Node 或 Rust。

## Quick Start

```bash
make all
./pbes list
./pbes run hello --data '{"name":"World"}'
./pbes --timeout 1s run-all --data '{"text":"hello plugin world","name":"reviewer","sleep":3}'
```

常用开发命令：

```bash
make demo          # 构建并运行完整演示
make test          # go test ./... -count=1
make check         # gofmt + go vet + 可选 staticcheck + tests
make clean         # 删除主程序、插件二进制和运行时状态
```

## Example Output

`make all` 后，示例插件会出现在 `plugins/bin/`：

```text
$ ./pbes list
NAME                 VERSION    STATE        DESCRIPTION
--------------------------------------------------------------------------------
crash                1.0.0      ENABLED      Always panics. Verifies process-level...
hello                1.0.0      ENABLED      Greets data['name']; the canonical he...
report               1.0.0      ENABLED      Generates a tiny markdown report. Dep...
slow                 1.0.0      ENABLED      Sleeps for data['sleep'] seconds (def...
word-counter         1.0.0      ENABLED      Counts words, lines, chars in data['t...
```

批量执行时，正常结果、插件 panic 和超时都会进入同一个汇总：

```text
$ ./pbes --timeout 1s run-all --data '{"text":"hello plugin world","name":"reviewer","sleep":3}'
PLUGIN               STATUS     DURATION  DETAIL
--------------------------------------------------------------------------------
crash                ERROR         6.1ms  ProcessExitError: plugin exited with ...
hello                OK            3.7ms  {"message":"hello, reviewer!"}
slow                 TIMEOUT    1003.3ms  TimeoutError: exceeded timeout of 1s
word-counter         OK           12.0ms  {"chars":18,"lines":1,"words":3}
report               OK            5.5ms  {"markdown":"## Report\n\n- words: 3\...

total=5  ok=3  error=1  timeout=1  skipped=0
```

## CLI

```text
pbes [global flags] <command> [command args]

Global flags:
  --plugin-dir DIR    plugin binary directory (default: plugins/bin)
  --timeout DUR       per-plugin execution timeout (default: 5s)
  --state-file PATH   persistent state file (default: .pbes/state.json)

Commands:
  list                       list discovered plugins and state
  info <name>                print plugin metadata as JSON
  enable <name>              mark a plugin ENABLED and persist that choice
  disable <name>             mark a plugin DISABLED and persist that choice
  run <name> [--data J]      execute one plugin
  run-all [--data J]         execute every eligible plugin
  reload                     rescan the plugin directory
  shell                      start an interactive shell with auto-reload

Environment:
  PBES_LOG_LEVEL=DEBUG|INFO|WARN|ERROR
  PBES_RELOAD_POLL_INTERVAL=500ms
```

`run` 和 `run-all` 也支持 `--data-file PATH`，适合输入 JSON 较长的场景。

## Architecture

```text
cmd/pbes
  -> internal/cli       命令解析和输出渲染
  -> internal/registry  插件发现、元数据探测、状态计算
  -> internal/runner    进程执行和错误分类
  -> internal/state     .pbes/state.json 持久化
  -> internal/depgraph  依赖解析和执行顺序
  -> pkg/pluginapi      公共插件 SDK 和 JSON 协议

plugins/<name>/main.go  示例插件源码
plugins/bin/<name>      编译后的插件可执行文件
```

主程序不会 import 任何具体插件包，只执行插件二进制并使用公共 JSON 协议通信。插件源码只依赖 `pkg/pluginapi`，所以新增插件不需要改主程序代码。

一次 `run` 的主要路径：

```text
CLI 解析 flags 和输入 JSON
  -> registry 加载 .pbes/state.json
  -> registry 扫描 plugins/bin 并用 action="meta" 探测元信息
  -> runner 向插件发送 action="run" 和输入数据
  -> runner 等待正常退出、超时或进程错误
  -> runner 返回 ExecutionResult JSON 或 run-all 汇总
```

## Plugin Protocol

主程序向插件 stdin 写入一个请求对象：

```json
{"action": "meta"}
{"action": "run", "data": {"name": "World"}}
```

插件向 stdout 写出一个响应对象：

```json
{"ok": true, "result": {"message": "hello, World!"}}
{"ok": false, "error_type": "ValidationError", "error": "missing required field 'text'"}
```

约定上，插件以 exit code 0 返回 `ok: false` 表示业务错误。非零退出、超时、非法 JSON、启动失败和输出过大属于系统级错误，由主程序分类。

## Writing a Go Plugin

Go 插件就是一个调用 `pluginapi.Serve` 的 `main` package：

```go
package main

import (
	"strings"

	"github.com/1scream/pbes-go/pkg/pluginapi"
)

func main() {
	pluginapi.Serve(pluginapi.Meta{
		Name:        "upper",
		Version:     "0.1.0",
		Description: "Uppercases data['text'].",
	}, run)
}

func run(data map[string]any) (map[string]any, error) {
	text, _ := data["text"].(string)
	return map[string]any{"upper": strings.ToUpper(text)}, nil
}
```

编译到插件目录后即可使用：

```bash
go build -o plugins/bin/upper ./plugins/upper
./pbes reload
./pbes run upper --data '{"text":"hi"}'
```

需要返回带类型的业务错误时，可以使用 `*pluginapi.BusinessError`：

```go
return nil, &pluginapi.BusinessError{
	Type:    "ValidationError",
	Message: "missing required field 'text'",
}
```

## Cross-Language Plugins

协议只要求 JSON-over-stdio，因此插件不必用 Go 写。下面这个 Python 脚本加上执行权限后，可以直接放进 `plugins/bin/`：

```python
#!/usr/bin/env python3
import json
import sys

req = json.load(sys.stdin)

if req["action"] == "meta":
    print(json.dumps({
        "ok": True,
        "result": {
            "name": "py-upper",
            "version": "0.1.0",
            "description": "Uppercases data['text']."
        }
    }))
elif req["action"] == "run":
    text = req.get("data", {}).get("text", "")
    print(json.dumps({"ok": True, "result": {"upper": text.upper()}}))
else:
    print(json.dumps({
        "ok": False,
        "error_type": "ProtocolError",
        "error": f"unknown action: {req['action']}"
    }))
```

```bash
chmod +x plugins/bin/py-upper
./pbes reload
./pbes run py-upper --data '{"text":"hi"}'
```

## Error Classification

`internal/runner` 会把执行结果分类成稳定的状态和错误类型：

| Scenario                        | Status    | ErrorType          | Notes                        |
| ------------------------------- | --------- | ------------------ | ---------------------------- |
| Plugin exits 0 with `ok: true`  | `OK`      |                    | `output` contains the result |
| Plugin exits 0 with `ok: false` | `ERROR`   | plugin-provided    | business error               |
| Timeout                         | `TIMEOUT` | `TimeoutError`     | child process is killed      |
| Panic or non-zero exit          | `ERROR`   | `ProcessExitError` | stderr tail is included      |
| Binary missing or cannot start  | `ERROR`   | `StartFailure`     | startup failure              |
| Invalid JSON response           | `ERROR`   | `ProtocolError`    | protocol violation           |
| Response exceeds stdout limit   | `ERROR`   | `ProtocolError`    | protects host memory         |

超时判断会放在 `exec.ExitError` 判断之前，因为被杀掉的子进程同样会返回非 nil 的进程错误。这个顺序可以避免把超时误报成普通进程退出。

## Plugin State and Dependencies

`registry` 会根据插件二进制、操作意图和依赖图计算最终状态：

- `ENABLED`：插件已发现、元数据有效、可以执行。
- `DISABLED`：插件被手动禁用，并持久化到 `.pbes/state.json`。
- `ERROR`：元数据探测失败，或插件返回了不合法的元数据。
- `UNSATISFIED`：插件本身有效，但依赖不可用。

插件可以在元数据中声明依赖：

```go
pluginapi.Serve(pluginapi.Meta{
	Name:        "report",
	Version:     "1.0.0",
	Description: "Generates a tiny markdown report.",
	Dependencies: []pluginapi.Dependency{
		{Name: "word-counter", Version: ">=1.0.0"},
	},
}, run)
```

版本约束支持 `>=1.2.0 <2.0.0`、`^1.2.0`、`=1.2.3` 等常见形式。`run-all` 会按依赖顺序执行，保证依赖先于依赖者运行。

依赖演示脚本会覆盖禁用级联、恢复和拓扑顺序：

```bash
./scripts/demo_deps.sh
```

## Hot Reload

`pbes shell` 会启动一个简单的交互式 REPL。shell 运行期间，标准库轮询 watcher 会观察 `plugins/bin/`，在插件二进制新增、删除或修改后触发 `registry.Reload`。

```bash
./pbes shell
pbes> list
pbes> reload
pbes> run hello --data '{"name":"shell"}'
pbes> exit
```

热加载演示脚本会临时移走一个插件二进制，等待 shell reload，再把它恢复：

```bash
./scripts/demo_hotreload.sh
```

## Design Notes

- **每次调用一个进程**：主程序保持简单，插件失败也不会污染 host 状态。
- **JSON-over-stdio 协议**：协议稳定，也方便接入不同语言实现的插件。
- **运行时零第三方依赖**：构建、运行和阅读代码都更直接。
- **只持久化禁用列表**：元数据、加载错误和依赖状态都从当前插件二进制重新计算。
- **轮询 watcher**：相比引入 fsnotify，标准库轮询更轻；在当前插件数量下 500ms 间隔成本很低。
- **顺序 run-all**：输出稳定、便于排查；后续如果需要并发，可以在 runner 外层扩展，不需要改插件协议。
- **不保留长连接插件进程**：生命周期管理更小。如果启动成本成为问题，可以在同一协议边界上替换为长连接 RPC 客户端。

## Project Layout

```text
pbes-go/
├── cmd/pbes/main.go
├── internal/
│   ├── cli/
│   ├── depgraph/
│   ├── logging/
│   ├── registry/
│   ├── result/
│   ├── runner/
│   ├── state/
│   ├── testutil/
│   ├── util/
│   └── watcher/
├── pkg/pluginapi/
├── plugins/
│   ├── crash/
│   ├── hello/
│   ├── report/
│   ├── slow/
│   ├── word-counter/
│   └── bin/              # generated by make all, ignored by git
├── scripts/
│   ├── demo_deps.sh
│   └── demo_hotreload.sh
├── go.mod
├── Makefile
└── README.md
```

## Development

```bash
make all
make test
make check
```

`make check` 会运行：

1. `gofmt -l .`
2. `go vet ./...`
3. `staticcheck`，如果本机已安装
4. `go test ./... -count=1`

`staticcheck` 是可选开发工具。未安装时，Makefile 会打印安装提示并继续执行。
