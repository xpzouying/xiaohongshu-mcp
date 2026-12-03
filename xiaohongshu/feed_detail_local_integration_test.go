//go:build integration

package xiaohongshu

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// feedDetailFixtureTiming 把详情流程里的拟人停顿压到 1ms，测试只关心截止时间。
type feedDetailFixtureTiming struct{}

func (feedDetailFixtureTiming) Timing() humanize.TimingProfile {
	d := humanize.LogNormal{Mu: -7, Min: time.Millisecond, Max: time.Millisecond}
	return humanize.TimingProfile{
		humanize.AfterNavigate: d,
		humanize.BetweenScroll: d,
		humanize.Reading:       d,
		humanize.AfterClick:    d,
	}
}

// feedDetailFixtureHTML 详情页：可滚动的评论区，extra 追加在评论之后。
func feedDetailFixtureHTML(extra string) string {
	return `<html><body><div class="note-scroller" style="height:400px;overflow:auto"><div class="comments-container">` +
		strings.Repeat(`<div class="parent-comment" style="height:120px">c</div>`, 5) +
		`</div></div>` + extra + `</body></html>`
}

// hangOnInput 第一次收到 event 时先同步请求 /hang-start 报到，再让主线程死循环，
// 此后发给页面的输入事件都等不到 ack。
func hangOnInput(event string) string {
	return `<script>document.addEventListener('` + event + `', () => {
		const x = new XMLHttpRequest(); x.open('GET', '/hang-start', false); x.send();
		while (true) {}
	}, { passive: false })</script>`
}

// TestFeedDetailLoadAllCommentsDeadline 加载评论时渲染进程不响应输入，详情请求也必须在截止时间后返回。
//
// 回归的是这个坑：rod 的 Mouse 绑定在建页时的那个 *rod.Page 上，Context()/Timeout()
// 克隆出的页面管不到它。滚轮、指针移动要等渲染进程回 ack，渲染进程卡住时这些调用
// 无视截止时间一直等，load_all_comments 的请求就永远挂住。
func TestFeedDetailLoadAllCommentsDeadline(t *testing.T) {
	humanize.SetProvider(feedDetailFixtureTiming{})
	t.Cleanup(func() { humanize.SetProvider(humanize.DefaultProvider{}) })
	b := newSearchFixtureBrowser(t)

	cases := []struct {
		name     string
		body     string
		deadline time.Duration
		// wantTitle 非空表示应正常取到详情
		wantTitle string
	}{
		// 卡在 smartScroll 的滚轮上
		{name: "wheel_hang", body: feedDetailFixtureHTML(hangOnInput("wheel")), deadline: 6 * time.Second},
		// 卡在把指针移进评论区的那一步
		{name: "mousemove_hang", body: feedDetailFixtureHTML(hangOnInput("mousemove")), deadline: 6 * time.Second},
		// 到底后正常取回详情：截止时间的兜底不能误伤正常请求
		{
			name: "normal",
			body: feedDetailFixtureHTML(`<div class="end-container">- THE END -</div>` +
				`<script>window.__INITIAL_STATE__ = {note: {noteDetailMap: {fid: {note: {noteId: "fid", title: "标题"}, comments: {list: [], cursor: "", hasMore: false}}}}}</script>`),
			deadline:  15 * time.Second,
			wantTitle: "标题",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hung := make(chan struct{})
			var hungOnce sync.Once

			page := b.MustPage()
			router := page.HijackRequests()
			router.MustAdd("*", func(h *rod.Hijack) {
				h.OnError = func(error) {}
				h.Response.SetHeader("Content-Type", "text/html; charset=utf-8")
				if h.Request.URL().Path == "/hang-start" {
					hungOnce.Do(func() { close(hung) })
					h.Response.SetBody("")
					return
				}
				h.Response.SetBody(tc.body)
			})
			go router.Run()
			t.Cleanup(func() { _ = router.Stop() })

			ctx, cancel := context.WithTimeout(context.Background(), tc.deadline)
			defer cancel()

			var (
				res      *FeedDetailResponse
				err      error
				panicked any
			)
			done := make(chan struct{})
			go func() {
				defer close(done)
				// 截止后 Must* 会 panic，生产里由 withPanicRecovery 转成错误
				defer func() { panicked = recover() }()
				res, err = NewFeedDetailAction(page).GetFeedDetailWithConfig(ctx, "fid", "tok", true, DefaultCommentLoadConfig())
			}()

			select {
			case <-done:
			case <-time.After(tc.deadline + 5*time.Second):
				t.Fatalf("截止时间 %v 过后 5s 仍未返回", tc.deadline)
			}

			if tc.wantTitle == "" {
				select {
				case <-hung:
				default:
					t.Fatal("页面没有卡住，用例没覆盖到输入卡死")
				}
				require.True(t, err != nil || panicked != nil, "卡住的页面不该取到详情")
				return
			}
			require.Nil(t, panicked)
			require.NoError(t, err)
			require.Equal(t, tc.wantTitle, res.Note.Title)
		})
	}
}
