# IDE MCP

[连接与授权](assets/overview.zh-Hans.md) · [Connection and permissions](assets/overview.md)

本模块独立于 Agent Manager，按需安装。后端和命令行客户端使用同一个 Go 程序。插件设置页使用宿主视图协议。配置只引用已安装的程序和插件私有状态目录下的连接描述文件。项目关闭、授权撤销或后端退出会使连接失效。连接凭据每次启用时重新生成。

在本目录运行 `make check` 和 `make package`。构建产物位于 `dist/package/` 和 `dist/*.zip`。客户端调用需要宿主公开相应的工作区方法。旧版宿主缺少这些方法时无法启用连接。
