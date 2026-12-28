//go:build integration

package xiaohongshu

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
)

// 弹窗本地选中与下次打开编辑页时的持久化结果分开模拟。所有请求都由夹具响应。
const authorFixture = `
<meta charset="utf-8">
<div class="publish-vue-container" noteid="%s">
 <input placeholder="标题" value="原标题">
 <div class="collection-plugin-wrapper">
  <button class="collection-plugin-button" onclick="menu.hidden=false">选择合集</button>
 </div>
 <div id="menu" class="collection-plugin-popover-content" hidden>
  %s
  <button class="popover-footer" onclick="modal.hidden=false">创建合集</button>
 </div>
 <button onclick="fetch('/save-note')">发布</button>
</div>
<div class="d-modal" id="modal" hidden>
 <div class="create-collection-form"><div class="create-collection-input"><input id="field" maxlength="20"></div></div>
 <div class="footer"><button class="create-btn" onclick="create()">创建并加入</button></div>
</div>
<script>
 async function create() {
  await fetch('/create?name='+encodeURIComponent(field.value));
  modal.hidden=true;
  document.querySelector('.collection-plugin-wrapper').innerHTML='<div class="collection-plugin-choose"><span class="collection-name">小旅行</span></div>';
 }
</script>`

func TestCreateCollectionLocal(t *testing.T) {
	b := newMentionFixtureBrowser(t)
	const item = `<div class="item"><span class="item-label">小旅行</span></div>`
	for _, tc := range []struct {
		name, status, failure string
		clicks                int32
	}{
		{"preview", "preview", "", 0},
		{"exists", "exists", "", 0},
		{"other", "", "其他合集", 0},
		{"duplicate", "", "多个同名", 0},
		{"stale title", "", "expected_title", 0},
		{"disabled", "", "控件", 0},
		{"wrong button", "", "按钮文字", 0},
		{"wrong input", "", "合集名", 0},
		{"created", "created", "", 1},
		{"first collection", "created", "", 1},
		{"stale readback", "unconfirmed", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var creates, saves, editors atomic.Int32
			var correct atomic.Bool
			router := b.HijackRequests()
			require.NoError(t, router.Add("*", "", func(h *rod.Hijack) {
				u := h.Request.URL()
				res := h.Response.SetHeader("Content-Type", "text/html; charset=utf-8", "Cache-Control", "no-store")
				switch u.Path {
				case "/publish/update":
					editors.Add(1)
					entries := strings.Replace(item, "小旅行", "小旅行攻略", 1)
					switch tc.name {
					case "exists":
						entries += item
					case "duplicate":
						entries = item + item
					case "first collection":
						entries = `<div class="empty">暂无合集</div>`
					}
					if correct.Load() && tc.name != "stale readback" {
						entries = item
					}
					page := fmt.Sprintf(authorFixture, u.Query().Get("id"), entries)
					switch tc.name {
					case "stale title":
						page = strings.Replace(page, "原标题", "新标题", 1)
					case "other":
						page = strings.Replace(page, "collection-plugin-button", "collection-plugin-choose", 1)
						page = strings.Replace(page, "选择合集", `<span class="collection-name">其他</span>`, 1)
					case "wrong button":
						page = strings.Replace(page, "创建并加入", "删除", 1)
					case "disabled":
						page = strings.Replace(page, `class="create-btn"`, `class="create-btn" disabled`, 1)
					case "wrong input":
						page = strings.Replace(page, `maxlength="20"`, `maxlength="2"`, 1)
					}
					res.SetBody(page)
				case "/create":
					creates.Add(1)
					correct.Store(u.Query().Get("name") == "小旅行")
					res.SetBody("ok")
				case "/save-note":
					saves.Add(1)
					res.SetBody("unexpected")
				default:
					res.SetBody("")
				}
			}))
			go router.Run()
			defer router.Stop()
			p := b.MustPage("about:blank")
			defer p.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 22*time.Second)
			defer cancel()
			req := CollectionRequest{Name: "小旅行", NoteID: "0123456789abcdef01234567", ExpectedTitle: "原标题", Confirm: tc.name != "preview"}
			result, err := req.Apply(ctx, p)
			if tc.failure != "" {
				require.ErrorContains(t, err, tc.failure)
			} else {
				require.NoError(t, err)
				require.Equal(t, tc.status, result.Status)
				require.False(t, result.NoteInCollection)
			}
			require.Equal(t, tc.clicks, creates.Load())
			require.Zero(t, saves.Load())
			if tc.clicks > 0 {
				require.True(t, correct.Load())
				require.EqualValues(t, 2, editors.Load())
			}
		})
	}
}
