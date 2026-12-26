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

// 由本地夹具应答所有页面请求，不访问小红书、不使用登录态。
func TestEditNoteTitleLocal(t *testing.T) {
	b := newSearchFixtureBrowser(t)
	for _, test := range []struct {
		name, status string
		submits      int32
		wantErr      string
	}{
		{"preview", "preview", 0, ""},
		{"stale", "", 0, "expected_title"},
		{"already", "unchanged", 0, ""},
		{"editor changed", "", 0, "编辑框标题"},
		{"content changed", "", 0, "正文发生变化"},
		{"missing", "", 0, "当前列表未找到"},
		{"duplicate", "", 0, "多条记录"},
		{"wrong action", "", 0, "编辑"},
		{"wrong route", "", 0, "编辑页"},
		{"wrong submit", "", 0, "按钮文字不符"},
		{"duplicate submit", "", 0, "唯一的笔记更新按钮"},
		{"disabled submit", "", 0, "按钮不可用"},
		{"success", "updated", 1, ""},
		{"readback stale", "unconfirmed", 1, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			var clicks atomic.Int32
			var saved atomic.Bool
			router := b.HijackRequests()
			require.NoError(t, router.Add("*", "", func(h *rod.Hijack) {
				u := h.Request.URL()
				res := h.Response.SetHeader("Content-Type", "text/html; charset=utf-8", "Cache-Control", "no-store")
				switch u.Path {
				case "/new/note-manager":
					title := "原标题"
					if test.name == "stale" {
						title = "手动修改"
					}
					if test.name == "already" || saved.Load() && test.name != "readback stale" {
						title = "目标标题"
					}
					other := titleCard("ff23456789abcdef01234567", "原标题")
					if test.name == "duplicate" {
						other = titleCard(exampleNoteID, title)
					}
					card := titleCard(exampleNoteID, title)
					if test.name == "missing" {
						card = ""
					}
					if test.name == "wrong action" {
						card = strings.Replace(card, "编辑", "权限设置", 1)
					}
					if test.name == "wrong route" {
						card = strings.Replace(card, "/publish/update", "/publish/publish", 1)
					}
					res.SetBody(other + card)
				case "/publish/update", "/publish/publish":
					title := "原标题"
					if test.name == "editor changed" {
						title = "他处修改"
					}
					handler := ""
					if test.name == "content changed" {
						handler = "document.querySelector('.ProseMirror').textContent='changed'"
					}
					// 与编辑页一样，按钮居中，组件宽度 65% 处只会点到空白。
					button := `<button class="ce-btn bg-red" style="width:110px;height:44px">发布</button>`
					switch test.name {
					case "wrong submit":
						button = strings.Replace(button, "发布", "存草稿", 1)
					case "duplicate submit":
						button += button
					case "disabled submit":
						button = strings.Replace(button, "<button", "<button disabled", 1)
					}
					res.SetBody(fmt.Sprintf(`<div class="publish-vue-container" noteid="%s">
 <input placeholder="填写标题" value="%s" oninput="%s">
 <div class="ProseMirror">正文 <a>#示例</a></div>
 <xhs-publish-btn style="display:block;width:680px;height:90px" is-publish="true" is-save-draft="false" submit-text="发布"></xhs-publish-btn>
 <script>
 const root = document.querySelector('xhs-publish-btn').attachShadow({mode:'closed'});
 root.innerHTML = '<div style="display:grid;place-items:center;height:100%%">%s</div>';
 for (const button of root.querySelectorAll('button')) {
   button.onclick = () => location.href='/done?id=%s&t='+encodeURIComponent(document.querySelector('input').value);
 }
 </script></div>`, u.Query().Get("id"), title, handler, button, u.Query().Get("id")))
				case "/done":
					clicks.Add(1)
					saved.Store(u.Query().Get("id") == exampleNoteID && u.Query().Get("t") == "目标标题")
					res.SetBody("done")
				default:
					res.SetBody("")
				}
			}))
			go router.Run()
			defer router.Stop()
			page := b.MustPage("about:blank")
			defer page.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
			defer cancel()
			e := TitleEdit{NoteID: exampleNoteID, ExpectedTitle: "原标题", NewTitle: "目标标题", Preview: test.name == "preview"}
			result, err := e.Apply(ctx, page)
			if test.wantErr != "" {
				require.ErrorContains(t, err, test.wantErr)
			} else {
				require.NoError(t, err)
				require.Equal(t, test.status, result.Status)
				require.Equal(t, exampleNoteID, result.NoteID)
			}
			require.Equal(t, test.submits, clicks.Load())
			if test.submits > 0 {
				require.True(t, saved.Load())
			}
		})
	}
}

func titleCard(id, title string) string {
	return fmt.Sprintf(`<div class="note-card" style="margin:20px" data-impression='{"noteTarget":{"value":{"noteId":"%s"}}}'>
 <span class="note-card__title">%s</span>
 <div class="note-card__actions">
 <span class="note-card__action-btn" style="display:inline-block;padding:10px" onmouseenter="this.nextElementSibling.nextElementSibling.hidden=false" onclick="location.href='/publish/update?id=%s'">操作</span>
 <span class="note-card__action-btn note-card__action-btn--del">删除</span>
 <div class="d-popover-tooltip" hidden>编辑</div>
 </div></div>`, id, title, id)
}
