package main

import (
	"flag"
	"os"

	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/browser"
	"github.com/xpzouying/xiaohongshu-mcp/configs"
	"github.com/xpzouying/xiaohongshu-mcp/cookies"
)

// version 构建版本号，发布时通过 -ldflags "-X main.version=vX.Y.Z" 注入。
var version = "dev"

func main() {
	var (
		headless bool
		port     string
		token    string
	)
	flag.BoolVar(&headless, "headless", true, "是否无头模式")
	flag.StringVar(&port, "port", ":18060", "端口")
	flag.StringVar(&token, "token", "", "鉴权 Token，留空则读取 AUTH_TOKEN")
	flag.Parse()
	if token == "" {
		token = os.Getenv("AUTH_TOKEN")
	}

	logrus.Infof("xiaohongshu-mcp version: %s", version)

	if configs.BrowserCDPURL() == "" {
		binPath, err := browser.EnsureBrowser()
		if err != nil {
			logrus.Fatalf("%v", err)
		}
		logrus.Infof("using browser binary: %s", binPath)

		configs.InitHeadless(headless)
		configs.SetFingerprintSeed(configs.ResolveFingerprintSeed(
			cookies.NewLoadCookie(cookies.GetCookiesFilePath())))
		configs.SetProxy(configs.ProxyFromEnv())
	} else {
		logrus.Info("using external Chromium via CDP")
	}

	// 初始化服务
	xiaohongshuService := NewXiaohongshuService()

	// 创建并启动应用服务器
	appServer := NewAppServer(xiaohongshuService, token)
	if err := appServer.Start(port); err != nil {
		logrus.Fatalf("failed to run server: %v", err)
	}
}
