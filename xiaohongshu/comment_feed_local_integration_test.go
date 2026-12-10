//go:build integration

package xiaohongshu

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// 找到评论后过了查找的 2 秒时限，仍能找到并点中回复按钮。
func TestLookupCommentOutlivesSearchTimeoutLocal(t *testing.T) {
	b := newSearchFixtureBrowser(t)
	for _, tc := range []struct {
		name, commentID, userID string
	}{
		{"按评论 ID", "c1", ""},
		{"按用户 ID", "", "u1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := b.MustPage("about:blank").Timeout(30 * time.Second)
			defer page.Close()
			page.MustSetDocumentContent(`
				<div class="comment-item" id="comment-c1">
					<span data-user-id="u1">用户</span>
					<div class="right"><div class="interactions">
						<button class="reply" style="width:60px;height:24px"
							onclick="document.body.dataset.replied = '1'">回复</button>
					</div></div>
				</div>`)

			el := lookupComment(page, tc.commentID, tc.userID)
			require.NotNil(t, el)

			time.Sleep(2500 * time.Millisecond)
			btn, err := el.Element(".right .interactions .reply")
			require.NoError(t, err)
			require.NoError(t, humanize.Click(btn))
			require.Equal(t, "1", page.MustEval(`() => document.body.dataset.replied`).Str())
		})
	}
}
