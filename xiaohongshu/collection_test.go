package xiaohongshu

import (
	"github.com/stretchr/testify/require"
	"testing"
)

const collectionFixtureID = "0123456789abcdef01234567"

func TestCollectionMatch(t *testing.T) {
	got, err := matchCollection([]string{"旅行计划", "旅行", "去旅行"}, "旅行")
	require.NoError(t, err)
	require.Equal(t, 1, got)
	for _, choices := range [][]string{nil, {"旅行日志"}, {"旅行", "旅行"}} {
		_, err := matchCollection(choices, "旅行")
		require.Error(t, err)
	}
	for _, name := range []string{"", " ", " 旅行", "旅行 ", "旅\n行", "选择合集"} {
		require.Error(t, validateCollectionName(name))
	}
	// 未指定合集时，连页面都不访问。
	require.NoError(t, selectPublishCollection(nil, ""))
	require.NoError(t, checkPublishCollection(nil, ""))
}

func TestCollectionEditValidation(t *testing.T) {
	e := CollectionEdit{NoteID: collectionFixtureID, ExpectedTitle: "原标题", Preview: true}
	require.NoError(t, e.Validate())
	e.Preview = false
	require.Error(t, e.Validate())
	e.Collection = "旅行"
	require.NoError(t, e.Validate())
	url := "https://creator.xiaohongshu.com/publish/update?id="
	require.True(t, e.matchesEditor(url+e.NoteID))
	for _, raw := range []string{
		url + "abcdef0123456789abcdef01", url + e.NoteID + "&id=" + e.NoteID,
		"https://example.org/publish/update?id=" + e.NoteID,
		"https://creator.xiaohongshu.com/publish/publish?id=" + e.NoteID,
	} {
		require.False(t, e.matchesEditor(raw))
	}
	e.ExpectedTitle = " "
	require.Error(t, e.Validate())
	e.ExpectedTitle = "标题"
	e.NoteID += "/"
	require.Error(t, e.Validate())
}
