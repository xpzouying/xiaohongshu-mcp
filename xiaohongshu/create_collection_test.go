package xiaohongshu

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCollectionRequestValidate(t *testing.T) {
	valid := CollectionRequest{NoteID: "0123456789abcdef01234567", ExpectedTitle: "原标题", Name: "设计笔记"}
	for _, name := range []string{"设计笔记", strings.Repeat("合", 20), strings.Repeat("🌷", 10)} {
		r := valid
		r.Name = name
		require.NoError(t, r.Validate())
	}
	for _, name := range []string{"", " 名", "名　", "名\n称", "选择合集", strings.Repeat("合", 21), strings.Repeat("🌷", 11)} {
		r := valid
		r.Name = name
		require.Error(t, r.Validate(), "%q", name)
	}
	for _, id := range []string{"", valid.NoteID + "x", strings.ToUpper(valid.NoteID), valid.NoteID + "&id=1"} {
		r := valid
		r.NoteID = id
		require.Error(t, r.Validate())
	}
	valid.ExpectedTitle = " "
	require.Error(t, valid.Validate())
}
