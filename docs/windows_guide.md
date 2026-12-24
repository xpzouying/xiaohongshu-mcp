# Windows 安装指南（避免环境变量问题）

在 Windows 部署过程，如果遇到问题，那么可以先参考本手册。

可以参考这里 https://github.com/xpzouying/xiaohongshu-mcp/issues/56

由于 xiaohongshu-mcp 采用的是 Go，NPX 则依赖 Node.JS。为了*避免后续遇到的环境变量等问题*，建议使用 Winget 来安装 Go 和 Node.JS，因为使用 Winget 安装后，Windows 会自动配置好对应的环境变量。

## 打开命令行
<img width="981" height="851" alt="打开命令行" src="https://github.com/user-attachments/assets/1170e4b4-5a47-41ae-9beb-6ca9bd896ede" />

1. Windows 搜索框中输入 CMD
2. 选择以管理员身份运行

## 安装 Go 
在*命令行*中使用以下命令安装 Go (截图如下）
<img width="762" height="164" alt="安装 Go" src="https://github.com/user-attachments/assets/621752cf-a757-41e6-9b14-45ff559537f3" />

```bash
 winget install GoLang.Go
```

## 安装 Node.JS
继续在*命令行*中使用以下命令安装 Node.JS (截图如下）
<img width="665" height="178" alt="安装 Node.JS" src="https://github.com/user-attachments/assets/e09f33cb-f6dc-46f1-824a-ed3c7929658f" />


```bash
 winget install OpenJS.NodeJS.LTS
```

祝大家使用 xiaohongshu-mcp 服务愉快哦~

# xiaohongshu-mcp Windows11快速搭建

## 1.  下载最新构建版本

[github.com](https://github.com/xpzouying/xiaohongshu-mcp/releases)

如果当前系统为Windows 则选择 xiaohongshu-mcp-windows-amd64.zip 下载

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_597379_Dw_WBLdYI-KsFlXm_1760067122?w=1137&h=633&type=image/png)

下载完解压文件

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_806026_wozodlNLyXADgJzQ_1760067150?w=1097&h=437&type=image/png)

在当前文件夹中右键打开终端

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_24479_igFOK7Lf332tlvkM_1760067218?w=1090&h=622&type=image/png)

先运行登录命令程序

```
./xiaohongshu-login-windows-amd64.exe
```

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_557435_MEWWz-JeHubKmkhc_1760067518?w=1709&h=810&type=image/png)

等待下载完

## 2. 安全软件拦截 `leakless.exe`

`leakless.exe` 是浏览器依赖用来在程序退出后清理 Chrome 进程的辅助程序。如果安全软件提示已拦截或隔离它，请保持防护开启，并保留隔离记录。

请先确认登录工具来自 [GitHub Releases](https://github.com/xpzouying/xiaohongshu-mcp/releases)。如果最新版仍被拦截，请在 [#935](https://github.com/xpzouying/xiaohongshu-mcp/issues/935) 补充工具版本、Windows 版本、安全软件名称、检测名称和报错文字。请勿上传隔离文件、Cookie 或二维码。

## 3.  启动程序

```
./xiaohongshu-login-windows-amd64.exe
```

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_986235_Vn-u3F7LZXOsYE6c_1760078263?w=1118&h=346&type=image/png)

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_215347_jIpS7bT7J6nQPIDs_1760078324?w=901&h=830&type=image/png)

登录小红书

启动MCP服务

```
./xiaohongshu-mcp-windows-amd64.exe
```

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_66988_0r6LHv0FuL9Aidlv_1760094345?w=970&h=291&type=image/png)

## 4.  MCP 验证

```
npx @modelcontextprotocol/inspector
```

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_861647_Lo0xw1oXyLKD5A2Y_1760165693?w=1074&h=452&type=image/png)

![](https://wdcdn.qpic.cn/MTY4ODg1NTIyMTY1ODI2NQ_260079_5FFeEfMTVXaLGXoz_1760165797?w=1905&h=937&type=image/png)

## 视频发布停在等待发布按钮

如果日志中出现 `wait_video` 和渲染进程退出码，请先确认退出发生在提交前还是提交后。提示「未提交」时，可以检查视频文件和内置浏览器版本后重试。若提示「已尝试提交」，请先核对创作者中心的笔记列表，避免重复发布。

在 Windows 的内置 Chromium 150 上，读取画布像素时可能触发渲染进程退出。视频发布会单独调整启动参数。其他操作继续使用原有设置。参见 [#954 的复现步骤](https://github.com/xpzouying/xiaohongshu-mcp/issues/954) 和 [离线抽帧对照结果](../assets/windows-video-checks.png)。
