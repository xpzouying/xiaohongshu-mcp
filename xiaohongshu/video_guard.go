package xiaohongshu

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
)

type videoKey struct{}

// 仅由发布流程读写，事件监听器只取消上下文。进入提交后不建议直接重试。
type videoAttempt struct {
	stage     string
	attempted bool
}

func videoAttemptFrom(ctx context.Context) *videoAttempt {
	v, _ := ctx.Value(videoKey{}).(*videoAttempt)
	return v
}

func videoPhase(ctx context.Context, stage string) {
	if v := videoAttemptFrom(ctx); v != nil && ctx.Err() == nil {
		v.stage = stage
		if stage == "submitting" {
			v.attempted = true
		}
		slog.Info("视频发布", "stage", stage, "submission_attempted", v.attempted)
	}
}

func (v *videoAttempt) failure(err error) error {
	state := "未提交"
	if v.attempted {
		state = "已尝试提交，结果待核对，请勿直接重发"
	}
	return fmt.Errorf("%s（阶段 %s）%w", state, v.stage, err)
}

type rendererExit struct{ code uint32 }

func (e *rendererExit) Error() string {
	return fmt.Sprintf("视频发布页面的渲染进程已退出（0x%08X）", e.code)
}

var errVideoClosed = errors.New("视频发布页面已关闭")
var errBrowserClosed = errors.New("视频发布浏览器连接已断开")

func videoEventError(target proto.TargetTargetID, ev proto.Event) error {
	switch e := ev.(type) {
	case *proto.TargetTargetCrashed:
		if e.TargetID == target {
			return &rendererExit{uint32(e.ErrorCode)}
		}
	case *proto.TargetTargetDestroyed:
		if e.TargetID == target {
			return errVideoClosed
		}
	}
	return nil
}

// Rod 已开启 Target 发现。仅订阅当前发布页，在选择文件之前就开始监听。
func watchVideo(ctx context.Context, page *rod.Page, cancel context.CancelCauseFunc) {
	events := page.Browser().Context(ctx).Event()
	target := page.TargetID
	go func() {
		for msg := range events {
			var crashed proto.TargetTargetCrashed
			var destroyed proto.TargetTargetDestroyed
			var err error
			switch {
			case msg.Load(&crashed):
				err = videoEventError(target, &crashed)
			case msg.Load(&destroyed):
				err = videoEventError(target, &destroyed)
			}
			if err != nil {
				cancel(err)
				return
			}
		}
		if ctx.Err() == nil {
			cancel(errBrowserClosed)
		}
	}()
}

func waitUnlessCancelled(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-t.C:
		return context.Cause(ctx)
	}
}

func videoRedirectOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() != creatorHost || u.User != nil {
		return false
	}
	inForm, blocked := creatorPublishRoute(raw)
	return !inForm && blocked == nil
}
