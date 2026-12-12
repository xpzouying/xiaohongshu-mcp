package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/proto"
	"github.com/sirupsen/logrus"
)

// OpenExternalPage 使用已有 Chromium 的默认配置，只清理本次创建的标签页和连接。
func OpenExternalPage(parent context.Context, endpoint string) (*rod.Page, func(), error) {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()

	wsURL, err := externalWebSocketURL(ctx, endpoint)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve external browser: %w", err)
	}

	dialer := &externalDialer{}
	ws := &cdp.WebSocket{Dialer: dialer}
	if err := ws.Connect(ctx, wsURL, nil); err != nil {
		if dialer.conn != nil {
			_ = dialer.conn.Close()
		}
		return nil, nil, fmt.Errorf("connect to external browser: %w", err)
	}

	stopCancel := context.AfterFunc(ctx, func() { _ = ws.Close() })
	defer stopCancel()

	b := rod.New().NoDefaultDevice().Client(cdp.New().Start(ws))
	if err := b.Connect(); err != nil {
		_ = ws.Close()
		return nil, nil, fmt.Errorf("initialize external browser: %w", err)
	}

	target, err := (proto.TargetCreateTarget{URL: "about:blank"}).Call(b)
	if err != nil {
		_ = ws.Close()
		return nil, nil, fmt.Errorf("create external browser tab: %w", err)
	}
	release := sync.OnceFunc(func() {
		defer ws.Close()
		closeCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		// 直接关闭当前标签页，避免等待 TargetDestroyed，也不会关闭共享浏览器。
		deadline, _ := closeCtx.Deadline()
		_ = dialer.conn.SetWriteDeadline(deadline)
		if _, err := (proto.TargetCloseTarget{TargetID: target.TargetID}).Call(b.Context(closeCtx)); err != nil {
			logrus.WithError(err).Debug("failed to close external browser tab")
		}
	})
	page, err := b.PageFromTarget(target.TargetID)
	if err != nil {
		release()
		return nil, nil, fmt.Errorf("attach to external browser tab: %w", err)
	}
	if err := dialer.conn.SetDeadline(time.Time{}); err != nil {
		release()
		return nil, nil, err
	}
	if !stopCancel() {
		release()
		return nil, nil, ctx.Err()
	}
	return page, release, nil
}

type externalDialer struct {
	conn net.Conn
}

func (d *externalDialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		_ = conn.Close()
		return nil, err
	}
	d.conn = conn
	return conn, nil
}

func externalWebSocketURL(ctx context.Context, endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || u.User != nil {
		return "", fmt.Errorf("expected an HTTP CDP endpoint or browser WebSocket URL")
	}
	if u.Scheme == "ws" {
		return browserWebSocketAddress(u), nil
	}
	if u.Scheme != "http" {
		return "", fmt.Errorf("expected an http:// or ws:// CDP endpoint")
	}

	u = u.JoinPath("json/version")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("CDP discovery returned HTTP %d", resp.StatusCode)
	}

	var version struct {
		WebSocketURL string `json:"webSocketDebuggerUrl"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&version); err != nil {
		return "", err
	}
	ws, err := url.Parse(version.WebSocketURL)
	if err != nil || ws.Scheme != "ws" || ws.Host == "" || ws.User != nil {
		return "", fmt.Errorf("CDP discovery did not return a ws:// browser endpoint")
	}
	return browserWebSocketAddress(ws), nil
}

func browserWebSocketAddress(u *url.URL) string {
	if u.Port() == "" {
		u.Host = net.JoinHostPort(u.Hostname(), "80")
	}
	return u.String()
}
