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

// 所有页面由本地夹具提供。新建页和更新页共用选择器，分别核对实际提交值与提交次数。
const collectionPickerHTML = `
<div class="collection-plugin-wrapper"><button class="collection-plugin-button"
 onclick="document.querySelector('.collection-plugin-popover-content').hidden=false">选择合集</button></div>
<div class="collection-plugin-popover-content" hidden>
 <div class="item"><button class="item-label">旅行计划</button></div>
 <div class="item"><button class="item-label">旅行</button></div>
 <button onclick="location.href='/create'">创建合集</button>
</div>
<script>
const menu = document.querySelector('.collection-plugin-popover-content');
function choose(name) {
 document.querySelector('.collection-plugin-wrapper').innerHTML =
  '<div class="collection-plugin-choose"><span class="collection-name">'+name+'</span></div>';
 menu.hidden=true;
}
for (const option of menu.querySelectorAll('.item-label')) {
 option.onclick = () => choose(option.textContent);
}
function save() {
 const selected = document.querySelector('.collection-name');
 location.href='/saved?name='+encodeURIComponent(selected?.textContent || '');
}
</script>`

func TestCollectionLocal(t *testing.T) {
	b := newMentionFixtureBrowser(t)
	for _, tc := range []struct {
		name, status, wantErr string
		submits               int32
	}{
		{"image", "", "", 1},
		{"video", "", "", 1},
		{"image missing", "", "未找到已有合集", 0},
		{"video duplicate", "", "同名合集", 0},
		{"preview", "preview", "", 0},
		{"already", "unchanged", "", 0},
		{"other", "", "已加入其他合集", 0},
		{"owner mismatch", "", "ID 不符", 0},
		{"stale title", "", "expected_title", 0},
		{"body changed", "", "正文有变化", 0},
		{"disabled", "", "不可用", 0},
		{"wrong choice", "", "目标不符", 0},
		{"updated", "updated", "", 1},
		{"stale readback", "unconfirmed", "", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var submits, creates atomic.Int32
			var saved atomic.Bool
			router := b.HijackRequests()
			require.NoError(t, router.Add("*", "", func(h *rod.Hijack) {
				u := h.Request.URL()
				res := h.Response.SetHeader("Content-Type", "text/html; charset=utf-8", "Cache-Control", "no-store")
				switch u.Path {
				case "/new/note-manager":
					owner := collectionFixtureID
					if tc.name == "owner mismatch" {
						owner = "abcdef0123456789abcdef01"
					}
					res.SetBody(fmt.Sprintf(`<div class="note-card" data-impression='{"other":"%s","noteTarget":{"value":{"noteId":"%s"}}}'>
      <span class="note-card__title">原标题</span></div>`, collectionFixtureID, owner))
				case "/publish/publish":
					picker := collectionPickerHTML
					if tc.name == "image missing" {
						picker = strings.Replace(picker, ">旅行<", ">其他<", 1)
					}
					if tc.name == "video duplicate" {
						picker = strings.Replace(picker, ">旅行计划<", ">旅行<", 1)
					}
					res.SetBody(`<div class="d-input"><input></div><div class="tiptap" role="textbox" contenteditable="true" style="height:50px"></div>` + picker +
						`<div class="publish-page-publish-btn"><button class="bg-red" onclick="save()">发布</button></div>`)
				case "/publish/update":
					markup := `<div class="publish-vue-container" noteid="` + u.Query().Get("id") + `">
      <input placeholder="标题" value="原标题"><div class="ProseMirror">正文</div>` + collectionPickerHTML +
						`<xhs-publish-btn style="display:block;height:56px" is-publish="true" is-save-draft="false"></xhs-publish-btn>
      <script>
       const root = document.querySelector('xhs-publish-btn').attachShadow({mode:'closed'});
       root.innerHTML='<button class="ce-btn bg-red" onclick="save()">发 布</button>';
      </script></div>`
					switch tc.name {
					case "other":
						markup += "<script>choose('其他')</script>"
					case "stale title":
						markup = strings.Replace(markup, "原标题", "新标题", 1)
					case "body changed":
						markup = strings.Replace(markup, "menu.hidden=true", "document.querySelector('.ProseMirror').textContent='改动';menu.hidden=true", 1)
					case "disabled":
						markup = strings.Replace(markup, "is-publish=", `submit-disabled="true" is-publish=`, 1)
					case "wrong choice":
						markup = strings.Replace(markup, "choose(option.textContent)", "choose('其他')", 1)
					}
					if tc.name == "already" || saved.Load() && tc.name != "stale readback" {
						markup += "<script>choose('旅行')</script>"
					}
					res.SetBody(markup)
				case "/create":
					creates.Add(1)
					res.SetBody("unexpected")
				case "/saved":
					submits.Add(1)
					saved.Store(u.Query().Get("name") == "旅行")
					res.SetBody("ok")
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
			page := p.Context(ctx)
			var err error
			var result *CollectionEditResult
			switch strings.Fields(tc.name)[0] {
			case "image":
				require.NoError(t, page.Navigate(urlOfPublic))
				err = submitPublish(ctx, page, "标题", "正文", nil, nil, nil, false, false, "", nil, "旅行")
			case "video":
				require.NoError(t, page.Navigate(urlOfPublic))
				err = submitPublishVideo(ctx, page, "标题", "正文", nil, nil, false, false, "", nil, "旅行")
			default:
				edit := CollectionEdit{NoteID: collectionFixtureID, ExpectedTitle: "原标题", Collection: "旅行", Preview: tc.name == "preview"}
				result, err = edit.Apply(ctx, page)
			}
			if tc.wantErr != "" {
				require.ErrorContains(t, err, tc.wantErr)
			} else {
				require.NoError(t, err)
			}
			if tc.status != "" {
				require.NotNil(t, result)
				require.Equal(t, tc.status, result.Status)
			}
			if tc.name == "preview" {
				require.Equal(t, []string{"旅行计划", "旅行"}, result.Options)
			}
			if tc.name == "already" || tc.name == "updated" {
				require.Equal(t, "旅行", result.Current)
			}
			require.Equal(t, tc.submits, submits.Load())
			require.Equal(t, tc.submits == 1, saved.Load())
			require.Zero(t, creates.Load())
		})
	}
}
