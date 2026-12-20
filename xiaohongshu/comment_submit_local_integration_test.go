//go:build integration

package xiaohongshu

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSubmitFeedCommentLocal(t *testing.T) {
	browser := newSearchFixtureBrowser(t)

	for _, tc := range []struct {
		name    string
		style   string
		onHover string
		want    string
	}{
		{"仅点击当前编辑器", "top: 1250px", "", "send"},
		{"浮层出现时停止点击", "top: 250px", `document.querySelector("#overlay").hidden = false`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := browser.MustPage("about:blank").Timeout(15 * time.Second)
			defer page.Close()
			otherComposer := `<div class="engage-bar"><div class="bottom"><button class="submit" id="other">发送</button></div></div>`
			if tc.onHover != "" {
				otherComposer = ""
			}
			page.MustSetDocumentContent(`
				<style>
					body { margin: 0; min-height: 2200px }
					#composer { position: absolute; left: 200px }
					#send, #overlay { width: 100px; height: 48px }
					.bottom { position: relative }
					#overlay { position: absolute; inset: 0 }
				</style>
				` + otherComposer + `
				<div id="composer" class="engage-bar active" style="` + tc.style + `">
					<div class="input-box"><div class="content-edit"><p id="editor" contenteditable="true">正文</p></div></div>
					<div class="bottom">
						<button class="submit" id="send"><span>发送</span></button>
						<button id="overlay" hidden>浮层</button>
					</div>
				</div>
				<script>
					document.addEventListener("click", event => {
						const button = event.target.closest("button");
						document.body.dataset.clicks = (document.body.dataset.clicks || "") + button.id;
					});
					document.querySelector("#send").addEventListener("mouseenter", () => {
						` + tc.onHover + `
					});
				</script>`)
			err := submitFeedComment(page.MustElement("#editor"))
			if tc.onHover == "" {
				require.NoError(t, err)
			} else {
				require.ErrorContains(t, err, "点击目标被其他元素遮挡")
			}
			clicks, err := page.MustElement("body").Attribute("data-clicks")
			require.NoError(t, err)
			if tc.want == "" {
				require.Nil(t, clicks)
			} else {
				require.NotNil(t, clicks)
				require.Equal(t, tc.want, *clicks)
			}
		})
	}
}
