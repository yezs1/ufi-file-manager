# UFI 文件管理（ufi-file-manager）

给 **UFI-TOOLS** 用的轻量文件管理插件：在原有功能列表里打开一个「文件管理」窗口，同时提供一个可直接访问的简洁网页。文件仍然存放在设备的原厂 Samba 共享里，本项目不替换 Samba，也不另存一份文件。

> 当前版本 **v1.0.0**，已在 MU3356 / UFI-TOOLS v4.1.6 上实测。它是面向受信任局域网的实验性工具，不是官方产品。

## 能做什么

- **两种入口，同一个界面**：独立的 `http://设备IP:8687/`，或 UFI-TOOLS 功能列表里的「文件管理」按钮。后者在页面内打开窗口，右上角可跳转到独立页面。
- **直接管理机内存储**：浏览原厂共享 `F50 Pro` 下的 `机内存储` 文件夹，显示大小、时间和剩余空间。
- **上传、下载**：支持选择多个文件依次上传、进度显示、取消；同名文件默认不覆盖，确认后覆盖。下载只针对普通文件，不打包文件夹。
- **日常文件操作**：新建文件夹、重命名、删除。删除前有确认提示；删除文件夹会递归删除里面的全部内容，**不能撤销，也没有回收站**。
- **桌面快捷方式**：界面提供 Windows `.lnk` 与 macOS `.webloc` 的生成脚本，让电脑直接打开 SMB 共享。它们是默认设备地址的便利工具，不是访问文件管理网页的必要条件。

## 工作原理

```text
电脑浏览器
   ├─ UFI-TOOLS 页面（:2333）里的「文件管理」按钮
   │      └─ 弹窗 iframe ───────────────┐
   └─ 独立网页 http://设备IP:8687/ ──────┤
                                         ▼
                          ufifiled（Go，静态编译，嵌入前端）
                                         │ SMB TCP 127.0.0.1:445，guest 空密码
                                         ▼
                          原厂 Samba：\\F50 Pro\机内存储
```

守护进程只做三件事：提供嵌入式网页、把 HTTP 文件操作转成 SMB 请求、把桌面快捷方式作为附件下载。它不维护数据库，不复制整个共享，不修改账号或 Samba 权限。设备端本身不需要浏览器常驻；关掉 UFI-TOOLS 页面后，独立页面和文件服务仍可用。插件部分只是一个很小的入口脚本，不是把文件管理逻辑塞进网页。

## 环境要求

- 已开启 root、可运行开机脚本的 UFI 设备；本项目在 `/data/adb/service.d` 方案下使用，安装与排错需要了解 ADB/root。
- 原厂文件共享正在运行，默认通过 `127.0.0.1:445` 以 `guest`、空密码访问共享 `F50 Pro`，可读写 `机内存储`。若你的固件共享名、账号或目录不同，需要改代码或参数后重新编译。
- 设备监听端口 `8687` 未被占用；防火墙/端口转发若存在，需放行局域网访问。
- UFI-TOOLS 页面插件适配基于 `PLUGIN_SETTING` 容器，测试版本为 v4.1.6。固件升级后页面结构可能变化。

## 快速开始（设备已有可用共享）

从 [Releases](https://github.com/yezs1/ufi-file-manager/releases) 下载预编译的 `ufifiled-linux-arm64-v1.0.0`，或按下文自行编译。确认二进制校验值：

| 文件 | 大小 | SHA-256 |
| --- | ---: | --- |
| `ufifiled-linux-arm64-v1.0.0` | 6,029,464 字节 | `6068256f16566733458b16dee105fa7f9e6b5723470272dc51d561aa3da8d4e0` |

以下命令在能连接设备 ADB 的电脑上执行；若你的环境需要 `adb root`、`su -c` 或其他提权方式，请相应调整。

```sh
adb push dist/ufifiled-linux-arm64-v1.0.0 /data/local/tmp/ufifiled
adb push scripts/ufi-filemanager-boot.sh /data/local/tmp/ufi-filemanager.sh
adb shell
su
mkdir -p /data/adb/ufi-filemanager
cp /data/local/tmp/ufifiled /data/adb/ufi-filemanager/ufifiled
chmod 700 /data/adb/ufi-filemanager/ufifiled
cp /data/local/tmp/ufi-filemanager.sh /data/adb/service.d/ufi-filemanager.sh
chmod 700 /data/adb/service.d/ufi-filemanager.sh
/data/adb/service.d/ufi-filemanager.sh
exit
exit
```

脚本会检查可执行文件是否存在、是否已有实例在运行，然后以 `umask 077` 后台启动，并把日志写到 `/data/adb/ufi-filemanager/service.log`。重新连接 ADB 后可以检查：

```sh
adb shell "pidof ufifiled; tail -n 20 /data/adb/ufi-filemanager/service.log"
```

启动后先打开 `http://设备IP:8687/`，确认能列出「机内存储」。本文的示例设备 IP 是 `192.168.0.1`。需要重启时可用 `kill $(pidof ufifiled)` 停掉后台进程；开机脚本会在下次启动时再拉起。卸载请删除 `/data/adb/ufi-filemanager` 和 `/data/adb/service.d/ufi-filemanager.sh`，再停止进程；不会删除共享里的文件。

### 在 UFI-TOOLS 中显示入口

1. 先备份 UFI-TOOLS 的自定义插件/页头内容。
2. 用你平时安装 UFI 自定义插件的方式加入 `plugin/file-manager.js`，插件名可取「文件管理」。该脚本是普通 IIFE，等待 `#PLUGIN_SETTING` 出现后在旁边的功能按钮区域追加一个「文件管理」按钮。
3. 刷新 UFI-TOOLS 页面。点击后弹出窗口并加载 `http://当前页面主机:8687/`；可随时点「关闭」，不会停止后台服务。

**只安装插件而不运行 `ufifiled` 是不够的**：独立地址和弹窗都会连接失败。反过来，只运行后台也能直接使用独立网页。

### 手工运行与参数

```sh
/data/adb/ufi-filemanager/ufifiled \
  --addr 0.0.0.0:8687 \
  --smb 127.0.0.1:445 \
  --share "F50 Pro" \
  --base "机内存储"
```

默认值就是上面四项。`--base` 是共享内的相对文件夹，不允许为空或包含反斜杠。当前版本 SMB 登录固定为 `guest`/空密码，没有命令行密码选项，避免把凭据写入进程参数；需要其他账号请修改 `main.go` 的 `connect()` 后重新构建。

## 从源码构建

要求 Go 1.23.6 或兼容的更新版本；无需 Node、CGO 或系统 SMB 库。运行时依赖只有原厂 SMB 服务。

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o dist/ufifiled-linux-arm64-v1.0.0 .
```

前端、快捷方式脚本通过 `go:embed` 编进二进制。普通 Windows/macOS/Linux 的本机 `go build` 也能做开发和运行单元测试，但要在设备上提供服务应使用 Linux ARM64 产物。发布二进制在干净的暂存源码树上构建，并检查过不存在本机绝对路径、访问令牌或私钥。

## 目录结构

```text
main.go                            HTTP 服务、SMB 客户端、路径校验
main_test.go                       路径、嵌入资源、请求守卫的单元测试
web/index.html                     自包含的深色文件管理界面（无 CDN/外部请求）
web/desktop/windows-shortcut.cmd   生成 Windows 网络位置 .lnk 的脚本
web/desktop/macos-shortcut.zip     含生成 macOS .webloc 的 .command 脚本
plugin/file-manager.js             UFI-TOOLS 轻量入口和 iframe 弹窗
scripts/ufi-filemanager-boot.sh    root 设备的启动辅助脚本
```

桌面脚本中的默认目标为 `\\192.168.0.1\F50 Pro\机内存储`（macOS 为对应的 `smb://guest@192.168.0.1/...`）。设备 IP 不同或账号不同时，需自行调整脚本内的目标地址。它们不是远程执行接口，只是供用户下载后在本机运行的文本文件。

## HTTP 接口与安全边界

内置页面同源调用以下接口；写操作要求请求头 `X-UFI-File: 1`，JSON 请求体上限 16 KiB。该请求头只是防止普通跨站表单误触发的守卫，**不是登录认证**。

| 方法与路径 | 作用 |
| --- | --- |
| `GET /` | 嵌入式文件管理页面 |
| `GET /shortcuts/windows`、`GET /shortcuts/macos` | 下载对应桌面快捷方式脚本 |
| `GET /api/list?path=目录` | 列出目录；`path` 为空表示「机内存储」根 |
| `GET /api/download?path=文件` | 下载普通文件；不提供目录打包 |
| `PUT /api/upload?path=文件&overwrite=0或1` | 流式上传；默认拒绝同名文件 |
| `POST /api/mkdir` | 请求体 `{"path":"父目录","name":"新文件夹"}` |
| `POST /api/rename` | 请求体 `{"path":"原路径","newName":"新名称"}` |
| `POST /api/delete` | 请求体 `{"path":"要删除的相对路径"}` |

- **仅用于受信任局域网**：`ufifiled` 绑定 `0.0.0.0:8687`，没有账号体系、TLS、审计账户或按目录授权。能访问端口的人基本能以 guest 共享权限上传、覆盖、重命名和删除文件。不要直接映射到公网，也不要在公共 Wi-Fi 上暴露。它的安全边界与原厂 Samba 的访客写权限相同或更宽松，并不会代替加固 Samba。
- **路径约束**：拒绝绝对路径、`.`/`..` 段、斜杠或反斜杠混入名称、控制字符、超长/非法 UTF-8；每一级用 `Lstat` 检查并拒绝符号链接与特殊文件。删除接口拒绝共享根目录。
- **写入策略**：新上传用独占创建，失败会清理未完成文件；覆盖上传先写隐藏临时文件，再把旧文件移作备份、换入新文件，失败时尽力恢复旧文件。断电、网络中断等极端情况仍可能需要手工清理 `.ufi-upload-*.tmp` / `.ufi-backup-*.tmp`。
- **删除不是事务**：文件夹递归删除途中若被权限或其他设备操作打断，可能只删了一部分；页面会提示刷新确认。
- **无遥测**：页面没有第三方字体、脚本、统计或外部 URL；文件只在本机浏览器、设备和原厂共享之间传输。日志可能包含错误信息，不含页面输入的文件内容。

## 已知限制

- 仅验证了 MU3356 / UFI-TOOLS v4.1.6 / 原厂 Samba guest 可写的组合；其他固件、共享配置或未 root 设备未验证。
- HTTP 不加密，页面与数据在局域网中明文传输；不要通过它传敏感凭据。敏感数据应使用加密归档，并关闭不必要的访客写权限。
- 上传为顺序逐个进行，大文件耗时取决于 Wi-Fi 与 SMB 性能；没有断点续传、后台队列或整目录上传。
- 没有多用户、锁文件、冲突合并、版本历史或回收站；其他设备同时在改同一个目录时以 SMB 当时状态为准。
- 默认快捷方式固定指向 `192.168.0.1`，改设备 IP 需修改脚本后重新打包；不影响独立网页和插件入口（它们从当前页面主机名取地址）。

## 许可证与声明

本项目代码采用 [MIT License](LICENSE)。第三方 Go 依赖及其许可证见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。UFI、KANO、ZTE 等名称仅用于说明兼容对象，本项目与相关厂商无隶属或背书关系。使用原厂共享、修改文件及在 root 设备上安装第三方服务存在风险，请自行备份重要数据。
