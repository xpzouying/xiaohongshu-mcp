package xiaohongshu

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const exampleNoteID = "0123456789abcdef01234567"

func TestTitleEditValidation(t *testing.T) {
	edit := TitleEdit{NoteID: exampleNoteID, ExpectedTitle: "旧标题", NewTitle: strings.Repeat("中", 20)}
	require.NoError(t, edit.Validate())
	for _, v := range []string{"", "   ", "开头 ", "a\nb", "a\rb", "a\u2028b", strings.Repeat("文", 21), strings.Repeat("z", 41)} {
		edit.NewTitle = v
		require.Error(t, edit.Validate(), "%q", v)
	}
	edit.NewTitle = "更正标题"
	for _, v := range []string{"", "1234", exampleNoteID + "-", strings.Repeat("g", 24)} {
		edit.NoteID = v
		require.Error(t, edit.Validate())
	}
}

func TestTitleEditChecksCurrentTitle(t *testing.T) {
	edit := TitleEdit{NoteID: exampleNoteID, ExpectedTitle: "原标题", NewTitle: "新标题"}
	same, err := edit.checkTitle("原标题")
	require.NoError(t, err)
	require.False(t, same)
	same, err = edit.checkTitle("新标题")
	require.NoError(t, err)
	require.True(t, same)
	_, err = edit.checkTitle("手动改过的标题")
	require.ErrorContains(t, err, "expected_title")
	require.NotContains(t, err.Error(), "手动改过")
}

func TestTitleEditIdentity(t *testing.T) {
	const card = `{"noteTarget":{"value":{"noteId":"0123456789abcdef01234567"}}}`
	require.Equal(t, exampleNoteID, managedNoteID(card))
	require.Empty(t, managedNoteID(`{"tracking":"0123456789abcdef01234567"}`))
	require.Empty(t, managedNoteID("{"))
	const edit = "https://creator.xiaohongshu.com/publish/update?id=" + exampleNoteID
	require.True(t, isNoteEditor(edit+"&noteType=video", exampleNoteID))
	for _, bad := range []string{edit + "1", edit + "&id=" + exampleNoteID, strings.Replace(edit, "update", "publish", 1), strings.Replace(edit, "https", "http", 1), strings.Replace(edit, ".com", ".com.example", 1), strings.Replace(edit, "?id=", "?redirect=", 1)} {
		require.False(t, isNoteEditor(bad, exampleNoteID), bad)
	}
}
