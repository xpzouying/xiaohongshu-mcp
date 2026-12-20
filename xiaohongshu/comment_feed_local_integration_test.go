//go:build integration

package xiaohongshu

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/stretchr/testify/require"
)

func TestConfirmRenderedCommentLocal(t *testing.T) {
	browser := newSearchFixtureBrowser(t)
	for _, tc := range []struct {
		name, input string
		bodies      map[string]string
		comments    []Comment
		previous    string
		want        bool
	}{
		{"普通评论", "纯文本", map[string]string{"new": "纯文本"}, nil, "", true},
		{"带表情", "前[偷笑R]后", map[string]string{"new": `前<img class="note-content-emoji">后`}, []Comment{{ID: "new", Content: "前[偷笑R]后"}}, "", true},
		{"纯表情回复", "[偷笑R]", map[string]string{"new": `<img class="note-content-emoji" width="20" height="20">`}, []Comment{{ID: "parent", SubComments: []Comment{{ID: "new", Content: "[偷笑R]"}}}}, "", true},
		{"不同评论各有一段", "前[偷笑R]后", map[string]string{"a": "前", "b": "后"}, []Comment{{ID: "a", Content: "前"}, {ID: "b", Content: "后"}}, "", false},
		{"表情不同", "前[偷笑R]后", map[string]string{"new": `前<img class="note-content-emoji">后`}, []Comment{{ID: "new", Content: "前[笑哭R]后"}}, "", false},
		{"纯文本与带表情不同", "前后", map[string]string{"new": `前<img class="note-content-emoji">后`}, []Comment{{ID: "new", Content: "前[笑哭R]后"}}, "", false},
		{"旧评论", "[偷笑R]", map[string]string{"old": `<img class="note-content-emoji" width="20" height="20">`}, []Comment{{ID: "old", Content: "[偷笑R]"}}, "old", false},
		{"原文存在但尚未渲染", "[偷笑R]", nil, []Comment{{ID: "new", Content: "[偷笑R]"}}, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := browser.MustPage("about:blank").Timeout(8 * time.Second)
			defer page.Close()
			var rows strings.Builder
			for id, body := range tc.bodies {
				fmt.Fprintf(&rows, `<div class="comment-item" id="comment-%s"><div class="comment-inner-container"><div class="right"><div class="content"><span class="note-text">%s</span></div></div></div></div>`, id, body)
			}
			state, err := json.Marshal(map[string]any{"note": map[string]any{"noteDetailMap": map[string]any{
				"note": map[string]any{"comments": CommentList{List: tc.comments}},
			}}})
			require.NoError(t, err)
			page.MustSetDocumentContent(`<div class="comments-container">` + rows.String() + `</div><script>window.__INITIAL_STATE__ = ` + string(state) + `</script>`)
			items, err := renderedCommentItems(page)
			require.NoError(t, err)
			previous := make(map[string]*rod.Element)
			if tc.previous != "" {
				require.Contains(t, items, tc.previous)
				previous[tc.previous] = items[tc.previous]
			}
			require.Equal(t, tc.want, waitCommentRendered(page, "note", tc.input, previous, 400*time.Millisecond))
		})
	}
}
