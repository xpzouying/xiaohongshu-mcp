//go:build integration

package xiaohongshu

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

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

			time.Sleep(commentLookupTimeout + 500*time.Millisecond)
			btn, err := el.Element(".right .interactions .reply")
			require.NoError(t, err)
			require.NoError(t, humanize.Click(btn))
			require.Equal(t, "1", page.MustEval(`() => document.body.dataset.replied`).Str())
		})
	}
}

// 指针停在别人昵称上弹出用户卡片、盖住回复按钮时，仍能点中回复按钮。
func TestClickReplyButtonUnderHoverCardLocal(t *testing.T) {
	b := newSearchFixtureBrowser(t)
	page := b.MustPage("about:blank").Timeout(30 * time.Second)
	defer page.Close()
	page.MustSetDocumentContent(`
		<div class="media-container" style="position:absolute;left:0;top:0;width:300px;height:500px"></div>
		<div style="position:absolute;left:320px;top:0;width:400px">
			<a class="name" style="display:block;height:20px">昵称</a>
			<div style="height:120px"></div>
			<button class="reply" style="width:60px;height:24px"
				onclick="document.body.dataset.replied = '1'">回复</button>
		</div>
		<div class="card" style="display:none;position:absolute;left:320px;top:24px;width:300px;height:200px;background:#fff">用户卡片</div>`)
	page.MustEval(`() => {
		const name = document.querySelector('.name'), card = document.querySelector('.card');
		let timer;
		const show = () => { clearTimeout(timer); timer = setTimeout(() => card.style.display = 'block', 300); };
		const hide = () => { clearTimeout(timer); timer = setTimeout(() => card.style.display = 'none', 300); };
		name.onmouseenter = show;
		card.onmouseenter = () => clearTimeout(timer);
		name.onmouseleave = hide;
		card.onmouseleave = hide;
	}`)

	page.Mouse.MustMoveTo(360, 10)
	page.MustWait(`() => document.querySelector('.card').style.display === 'block'`)

	require.NoError(t, clickReplyButton(page, page.MustElement(".reply")))
	require.Equal(t, "1", page.MustEval(`() => document.body.dataset.replied`).Str())
}

// 接近回复按钮时弹出用户卡片盖住按钮：不能点到卡片，退回去再试后点中回复按钮。
func TestClickReplyButtonRetriesWhenCardPopsLocal(t *testing.T) {
	b := newSearchFixtureBrowser(t)
	page := b.MustPage("about:blank").Timeout(30 * time.Second)
	defer page.Close()
	page.MustSetDocumentContent(`
		<div class="media-container" style="position:absolute;left:0;top:0;width:300px;height:500px"></div>
		<button class="reply" style="position:absolute;left:400px;top:200px;width:60px;height:24px">回复</button>
		<a class="card" href="#" style="display:none;position:absolute;left:350px;top:150px;width:200px;height:150px;background:#fff">用户卡片</a>`)
	page.MustEval(`() => {
		const reply = document.querySelector('.reply'), card = document.querySelector('.card');
		window.HIT = [];
		document.addEventListener('click', e => { e.preventDefault(); window.HIT.push(e.target.className); }, true);
		let shown = false, timer;
		reply.addEventListener('mouseenter', () => {
			if (!shown) { shown = true; card.style.display = 'block'; }
		});
		document.addEventListener('mousemove', e => {
			clearTimeout(timer);
			if (!card.contains(e.target)) timer = setTimeout(() => card.style.display = 'none', 300);
		});
	}`)

	require.NoError(t, clickReplyButton(page, page.MustElement(".reply")))
	require.Equal(t, "reply", page.MustEval(`() => window.HIT.join(',')`).Str())
}
