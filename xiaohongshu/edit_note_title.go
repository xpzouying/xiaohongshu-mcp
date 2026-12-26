package xiaohongshu

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	xhserrors "github.com/xpzouying/xiaohongshu-mcp/errors"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
	"github.com/xpzouying/xiaohongshu-mcp/pkg/xhsutil"
)

const noteManagerURL = "https://" + creatorHost + "/new/note-manager?source=official"

var titleNoteID = regexp.MustCompile(`^[0-9a-f]{24}$`)

// TitleEdit 只允许在本人笔记的原标题仍符合预期时修改。
type TitleEdit struct {
	NoteID        string
	ExpectedTitle string
	NewTitle      string
	Preview       bool
}

type TitleEditResult struct {
	NoteID  string `json:"note_id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

func (e TitleEdit) Validate() error {
	if !titleNoteID.MatchString(e.NoteID) {
		return errors.New("note_id 必须是 24 位小写十六进制笔记 ID")
	}
	trimmed := strings.TrimSpace(e.NewTitle)
	if trimmed == "" || trimmed != e.NewTitle || strings.IndexFunc(trimmed, unicode.IsControl) >= 0 || strings.ContainsAny(trimmed, "\u2028\u2029") {
		return errors.New("新标题须为非空单行文本，首尾不能有空白")
	}
	if xhsutil.CalcTitleLength(e.NewTitle) > 20 {
		return errors.New("标题长度超过限制")
	}
	return nil
}

func (e TitleEdit) checkTitle(title string) (bool, error) {
	if title == e.NewTitle {
		return true, nil
	}
	if title != e.ExpectedTitle {
		return false, errors.New("原标题与 expected_title 不一致，未提交。请先重新读取笔记")
	}
	return false, nil
}

func (e TitleEdit) result(status, message string) *TitleEditResult {
	return &TitleEditResult{NoteID: e.NoteID, Status: status, Message: message}
}

// Apply 在管理页、编辑页和提交后的管理页分别核对同一笔记。
func (e TitleEdit) Apply(ctx context.Context, page *rod.Page) (*TitleEditResult, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	p := page.Context(ctx).Timeout(150 * time.Second)
	defer p.CancelTimeout()
	card, title, err := e.managerCard(p)
	if err != nil {
		return nil, err
	}
	same, err := e.checkTitle(title)
	if err != nil {
		return nil, err
	}
	if same {
		return e.result("unchanged", "标题已是目标值，未提交"), nil
	}
	if err := openTitleEditor(p, card); err != nil {
		return nil, err
	}
	input, body, err := e.editor(p, e.ExpectedTitle)
	if err != nil {
		return nil, err
	}
	if e.Preview {
		if _, err := titleSubmitButton(p); err != nil {
			return nil, err
		}
		return e.result("preview", "已核对本人笔记及编辑页原标题，未写入或提交"), nil
	}
	closeFeatureGuide(p)
	if err := input.SelectAllText(); err != nil {
		return nil, err
	}
	if err := input.Input(e.NewTitle); err != nil {
		return nil, err
	}
	humanize.Delay(p.GetContext(), humanize.AfterType)
	if err := checkTitleMaxLength(p); err != nil {
		return nil, err
	}
	btn, err := waitForPublishButtonClickable(p, 8*time.Second)
	if err != nil {
		return nil, err
	}
	if !btn.isWidget {
		return nil, errors.New("当前页面没有可用的笔记更新组件，未提交")
	}
	submit, err := titleSubmitButton(p)
	if err != nil {
		return nil, err
	}
	if disabled, err := submit.Attribute("disabled"); err != nil || disabled != nil {
		return nil, errors.New("笔记更新按钮不可用，未提交")
	}
	_, after, err := e.editor(p, e.NewTitle)
	if err != nil {
		return nil, err
	}
	if body != after {
		return nil, errors.New("正文发生变化，未提交")
	}
	// 点击后即使发生超时也不能重试，只有再次读到目标标题才报告成功。
	pending := e.result("unconfirmed", "已尝试提交，尚未确认。请稍后核对原笔记，不要重复提交")
	if err := humanize.ClickChecked(submit.Timeout(6 * time.Second)); err != nil {
		return pending, nil
	}
	// 新建发布页和更新页的跳转条件不同。更新请求可能仍在处理中，不能用原标签页刷新来验证。
	waitForEditNavigation(p)
	reader, err := p.Browser().Context(p.GetContext()).Page(proto.TargetCreateTarget{})
	if err != nil {
		return pending, nil
	}
	_, actual, err := e.managerCard(reader.Context(p.GetContext()))
	if err != nil || actual != e.NewTitle {
		return pending, nil
	}
	return e.result("updated", "已从笔记管理回读并确认新标题"), nil
}

// 更新页的发布组件横跨整行，只有内部的按钮可以提交。不能沿用新建页的相对坐标。
func titleSubmitButton(page *rod.Page) (*rod.Element, error) {
	widgets, err := page.Elements("xhs-publish-btn")
	if err != nil || len(widgets) != 1 {
		return nil, errors.New("未识别唯一的笔记更新组件，未提交")
	}
	root, err := widgets[0].ShadowRoot()
	if err != nil {
		return nil, errors.New("未能读取笔记更新组件，未提交")
	}
	buttons, err := root.Elements("button.ce-btn.bg-red")
	if err != nil || len(buttons) != 1 {
		return nil, errors.New("未识别唯一的笔记更新按钮，未提交")
	}
	label, err := buttons[0].Text()
	if err != nil || strings.Join(strings.Fields(label), "") != "发布" {
		return nil, errors.New("更新按钮文字不符，未提交")
	}
	return buttons[0], nil
}

// data-impression 还包含其他标识，属性选择器仅用于初筛。
func managedNoteID(raw string) string {
	var meta struct {
		NoteTarget struct {
			Value struct {
				NoteID string `json:"noteId"`
			} `json:"value"`
		} `json:"noteTarget"`
	}
	if json.Unmarshal([]byte(raw), &meta) != nil {
		return ""
	}
	return meta.NoteTarget.Value.NoteID
}

func (e TitleEdit) managerCard(page *rod.Page) (*rod.Element, string, error) {
	if err := page.Navigate(noteManagerURL); err != nil {
		return nil, "", err
	}
	sel := `.note-card[data-impression*="` + e.NoteID + `"]`
	wait := page.Timeout(48 * time.Second)
	defer wait.CancelTimeout()
	if _, err := wait.Element(".note-card[data-impression] .note-card__title"); err != nil {
		if blocked := CheckPageBlocked(page); blocked != nil {
			return nil, "", blocked
		}
		if onCreatorLogin(page) {
			return nil, "", xhserrors.ErrLoginRequired
		}
		return nil, "", fmt.Errorf("笔记管理列表为空或尚未就绪: %w", err)
	}
	if route, _, _ := strings.Cut(titlePageURL(page), "?"); route != "https://"+creatorHost+"/new/note-manager" {
		return nil, "", errors.New("已离开笔记管理，无法核对笔记")
	}
	cards, err := page.Elements(sel)
	if err != nil {
		return nil, "", err
	}
	var match *rod.Element
	for _, card := range cards {
		raw, err := card.Attribute("data-impression")
		if err != nil {
			return nil, "", err
		}
		if raw == nil || managedNoteID(*raw) != e.NoteID {
			continue
		}
		visible, err := card.Visible()
		if err != nil {
			return nil, "", err
		}
		if !visible {
			continue
		}
		if match != nil {
			return nil, "", errors.New("笔记 ID 对应多条记录，未提交")
		}
		match = card
	}
	if match == nil {
		return nil, "", errors.New("本人笔记管理当前列表未找到该笔记 ID")
	}
	title, err := match.Timeout(3 * time.Second).Element(".note-card__title")
	if err != nil {
		return nil, "", err
	}
	value, err := title.Property("textContent")
	if err != nil {
		return nil, "", err
	}
	return match, value.Str(), nil
}

func openTitleEditor(page *rod.Page, card *rod.Element) error {
	if err := card.Hover(); err != nil {
		return err
	}
	// 编辑与置顶、删除共用图标按钮样式。必须再核对悬停提示，不按序号盲点。
	controls, err := card.Elements(`.note-card__actions > span.note-card__action-btn:not(.note-card__action-btn--del):has(+ .note-card__action-btn--del)`)
	if err != nil || len(controls) != 1 {
		return errors.New("未找到唯一的笔记编辑入口")
	}
	if has, old, err := page.HasR(".d-popover-tooltip", "^编辑$"); err != nil || has && isElementVisible(old) {
		return errors.New("已有其他编辑提示，无法确认目标")
	}
	if err := controls[0].Hover(); err != nil {
		return err
	}
	tip := page.Timeout(3 * time.Second)
	defer tip.CancelTimeout()
	label, err := tip.ElementR(".d-popover-tooltip:not([hidden]):not([aria-hidden=true])", "^编辑$")
	if err != nil || label.WaitVisible() != nil {
		return errors.New("未确认「编辑」提示，未点击")
	}
	if text, err := label.Text(); err != nil || strings.TrimSpace(text) != "编辑" {
		return errors.New("编辑入口已变化，未点击")
	}
	return humanize.ClickChecked(controls[0])
}

func titlePageURL(page *rod.Page) string {
	tree, err := (proto.PageGetFrameTree{}).Call(page)
	if err != nil || tree.FrameTree == nil || tree.FrameTree.Frame == nil {
		return ""
	}
	return tree.FrameTree.Frame.URL
}

func waitForEditNavigation(page *rod.Page) {
	p := page.Timeout(10 * time.Second)
	defer p.CancelTimeout()
	ticker := time.NewTicker(350 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.GetContext().Done():
			return
		case <-ticker.C:
			u, err := url.Parse(titlePageURL(p))
			if err == nil && u.Host == creatorHost && u.Path != "/publish/update" {
				return
			}
		}
	}
}

func isNoteEditor(raw, id string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != creatorHost || u.User != nil || u.EscapedPath() != "/publish/update" {
		return false
	}
	q, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(q["id"]) == 1 && q.Get("id") == id
}

func (e TitleEdit) editor(page *rod.Page, want string) (*rod.Element, string, error) {
	root := `.publish-vue-container[noteid="` + e.NoteID + `"]`
	sel := root + ` input[placeholder*="标题"]`
	wait := page.Timeout(35 * time.Second)
	defer wait.CancelTimeout()
	if _, err := wait.Element(sel); err != nil {
		return nil, "", errors.New("未打开目标笔记的标题编辑器，未提交")
	}
	if _, err := wait.Element(root + " .ProseMirror"); err != nil {
		return nil, "", errors.New("未找到原笔记正文，未提交")
	}
	if _, err := wait.Element(`xhs-publish-btn[is-publish="true"][is-save-draft="false"]`); err != nil {
		return nil, "", errors.New("未确认更新控件，未提交")
	}
	if !isNoteEditor(titlePageURL(page), e.NoteID) {
		return nil, "", errors.New("当前页面不是指定笔记的编辑页，未提交")
	}
	inputs, err := page.Elements(sel)
	if err != nil || len(inputs) != 1 || !isElementVisible(inputs[0]) {
		return nil, "", errors.New("无法确认标题输入框，未提交")
	}
	v, err := inputs[0].Property("value")
	if err != nil || v.Str() != want {
		return nil, "", errors.New("编辑框标题与预期不一致，未提交")
	}
	body, err := page.Element(root + " .ProseMirror")
	if err != nil {
		return nil, "", err
	}
	html, err := body.Property("innerHTML")
	if err != nil {
		return nil, "", fmt.Errorf("读取正文失败: %w", err)
	}
	return inputs[0], html.Str(), nil
}
