# Agent 笔记：插件回调的文档身份与语义着色开关

状态：已实现

## 先说结论

插件用回调中的公开文档 ID 读取同一版本的未保存文本。关闭语义着色后，编辑器清除现有的语义颜色，并停止询问语言服务器和插件。再次开启时会为当前文档重新查询，旧请求无法改变新一轮显示。语言服务器退出后，编辑器清除该服务的语义颜色。同一文档版本可以接收重启后服务发出的新颜色。

## 问题

[#2696](https://github.com/1lck/Lithe-IDEA/issues/2696) 涉及语义着色、悬浮、补全和两条定义路径。工作台曾把自己的数字文档编号放进五处回调，插件原样传给快照接口时收到 `notFound`。编辑器动作等已改正的入口可作为对照，详见[编辑器扩展架构 Note](../architecture/2026-10-31-plugin-editor-extension-apis.md)。

文档已经与语言服务器同步，但服务器不提供语义标记时，宿主会询问注册的插件。原实现只在定时调度处检查开关。关闭着色后输入文本，同步完成会直接恢复查询，合成插件可读取同版本未保存文本并把 `class` 颜色画回来。关闭再打开时，文档甚至可以保持在相同版本，旧结果也可能盖掉新的颜色。

服务退出也可能发生在同一个文档版本。最后一次语义标记回复已在后台转成待绘制的颜色，服务退出时编辑器先清除了已显示的颜色。退出流程复用了旧的文档着色状态，窗口处理队列时就可能把旧颜色重新画出来。

## 决策

- 发出五处编辑器回调时，复用工作台已有的公开文档身份。插件按原样回传 ID，核对快照返回的版本后再回答。
- 五处回调改完后，宿主不再向插件发送数字句柄，`tests/start` 的 `onFinish` 回包只按公开 ID 查找文档，删除为过渡期保留的十进制字符串回退。
- 在真正发出语义标记请求的位置检查开关。文档同步结束直接恢复语义请求时遵循同一设置。
- 关闭着色使用既有清图和语义请求释放流程。定时触发和收到的准备结果在窗口线程核对发起时的文档着色状态与当前文档版本。再次开启会换一份状态，旧结果无法写入。
- 释放语言服务器的文档时，清图并丢弃对应的着色状态。这样，以前排队的绘制和定时请求即使还有相同的文档版本，也无法通过状态身份检查。原来的项目和服务实例检查继续负责拦截切换项目及重复退出事件。
- 语言服务器优先，已同步且语言服务器不提供语义标记时才走已有插件回退。语义着色开关只控制对应的显示层。独立前景颜色和基础语法着色照常显示。

例如，在合成插件返回颜色前关闭开关，再开启并得到同一版本的新颜色。迟到的旧结果应被丢弃。只比较文档版本无法区分这两次着色请求。

## 考虑过的备选方案

- 在快照服务接受裸数字。这样仍会把内部编号发给插件，也会另开一个可解析的身份入口。
- 继续在 `onFinish` 保留十进制字符串回退。宿主已不再发出数字句柄，插件拿不到可以这样回传的值，回退只会让第二种身份写法长期留在宿主里。Core 契约 README 中“数字句柄回传十进制字符串”的说明随之过时。
- 只在设置界面或定时触发处检查开关。这样会漏掉文档同步完成的直接查询，以及已发出、尚未画到屏幕的结果。
- 退出时只清图并重置请求版本。队列里的绘制仍会识别出原来的着色状态。沿用文档着色状态的身份检查可以同时处理排队的绘制和定时请求。

## 后果

关闭着色后编辑与同步照常进行。已发给插件的函数调用可以正常结束，回包在宿主绘制边界失效。代价是关闭着色时在途的插件调用不会被提前取消，最长占用到 20 秒超时。插件若在 `onFinish` 回包中写十进制编号而不是收到的公开 ID，对应文档不会重新收集编辑器动作。下一次文档同步会为重启的服务创建新的着色状态。

## 验证

- `scripts/desktop/desktop-go.sh test ./internal/workbench -run '^Test(RegisteredProvidersCanReadCallbackDocument|ProviderSemanticHighlight|SemanticHighlightSwitch)'`。用宿主注册的合成插件验证五条快照路径。开关修复前保留 ID 修复时，关闭后编辑会调用插件并重新画出类名颜色，迟到的颜色也会覆盖关闭和重新开启后的状态。修复后检查回包失效，并确认重新开启可应用新的结果。
- `scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/workbench -run '^TestVisualProviderSemanticHighlightDisabledDuringEdit$'`。设置 `LITHE_VISUAL_OUTPUT_DIR` 后生成关闭开关并编辑的明暗、中英文原图。使用保留文档 ID 修复的基线对照同一编辑器区域。
- `scripts/desktop/desktop-go.sh test -race -tags vivahead ./internal/workbench -run '^TestSemanticTokensDiscardPreparedResultWhenServerExits$'`。让真实宿主请求和登记合成语言服务器的标记。先显示一批标记，再让后台准备最后一批标记后处理退出，最后让窗口绘制。保留文档 ID 与开关修复的对照树会重新画出旧颜色。修复后检查清色、版本保持及同 ID 新服务同步后恢复着色。
- `scripts/desktop/desktop-go.sh test -tags 'vivahead lithevisual' ./internal/workbench -run '^TestVisualSemanticTokensAfterServerExit$'`。在相同主题、语言和尺寸下，于服务退出及窗口绘制完成后截图。

## 适用范围

- `desktop/internal/workbench/semantic_tokens.go`
- `desktop/internal/workbench/pluginsemantics.go`
- `desktop/internal/workbench/plugin_tests.go`
- `desktop/internal/workbench/semantic_provider_tokens_test.go`
- `desktop/internal/workbench/semantic_tokens_test.go`
