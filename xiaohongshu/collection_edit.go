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

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// CollectionEdit 只允许把未分组的本人笔记加入一个已有合集。
type CollectionEdit struct {
	NoteID, ExpectedTitle, Collection string
	Preview                           bool
}

type CollectionEditResult struct {
	NoteID  string   `json:"note_id"`
	Status  string   `json:"status"`
	Current string   `json:"current_collection,omitempty"`
	Options []string `json:"available_collections,omitempty"`
	Message string   `json:"message,omitempty"`
}

var collectionNoteID = regexp.MustCompile("^[0-9a-f]{24}$")

func (e CollectionEdit) Validate() error {
	if !collectionNoteID.MatchString(e.NoteID) {
		return errors.New("note_id 必须是 24 位小写十六进制笔记 ID")
	}
	if strings.TrimSpace(e.ExpectedTitle) == "" {
		return errors.New("必须提供笔记当前标题 expected_title")
	}
	if e.Preview && e.Collection == "" {
		return nil
	}
	return validateCollectionName(e.Collection)
}

func (e CollectionEdit) matchesEditor(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != creatorHost || u.User != nil || u.EscapedPath() != "/publish/update" {
		return false
	}
	values, err := url.ParseQuery(u.RawQuery)
	return err == nil && len(values["id"]) == 1 && values.Get("id") == e.NoteID
}

func (e CollectionEdit) readEditor(p *rod.Page) (string, error) {
	tree, err := (proto.PageGetFrameTree{}).Call(p)
	if err != nil || tree.FrameTree == nil || tree.FrameTree.Frame == nil || !e.matchesEditor(tree.FrameTree.Frame.URL) {
		return "", errors.New("无法确认原笔记编辑页地址")
	}
	root := `.publish-vue-container[noteid="` + e.NoteID + `"]`
	title, err := uniqueVisibleCollectionElement(p, root+` input[placeholder*="标题"]`)
	if err != nil {
		return "", errors.New("未识别原笔记标题")
	}
	v, err := title.Property("value")
	if err != nil || v.Str() != e.ExpectedTitle {
		return "", errors.New("笔记标题与 expected_title 不一致")
	}
	body, err := uniqueVisibleCollectionElement(p, root+" .ProseMirror")
	if err != nil {
		return "", errors.New("未识别原笔记正文")
	}
	html, err := body.Property("innerHTML")
	if err != nil {
		return "", errors.New("无法核对原笔记正文")
	}
	return html.Str(), nil
}

// 笔记管理卡片还包含其他 ID，只接受 noteTarget 指向本人指定笔记的记录。
func (e CollectionEdit) verifyOwner(p *rod.Page) error {
	if err := p.Navigate("https://" + creatorHost + "/new/note-manager?source=official"); err != nil {
		return err
	}
	if _, err := p.Element(".note-card[data-impression] .note-card__title"); err != nil {
		return errors.New("请确认已登录创作中心且笔记管理可访问")
	}
	card, err := uniqueVisibleCollectionElement(p, `.note-card[data-impression*="`+e.NoteID+`"]`)
	if err != nil {
		return errors.New("本人笔记管理当前列表未找到唯一目标笔记")
	}
	value, err := card.Attribute("data-impression")
	var data struct {
		NoteTarget struct{ Value struct{ NoteID string } }
	}
	if err != nil || value == nil || json.Unmarshal([]byte(*value), &data) != nil || data.NoteTarget.Value.NoteID != e.NoteID {
		return errors.New("笔记管理记录与目标 ID 不符")
	}
	title, err := card.Element(".note-card__title")
	if err != nil {
		return err
	}
	text, err := title.Property("textContent")
	if err != nil || text.Str() != e.ExpectedTitle {
		return errors.New("笔记管理标题与 expected_title 不一致")
	}
	return nil
}

func (e CollectionEdit) open(p *rod.Page) (string, error) {
	if err := p.Navigate("https://" + creatorHost + "/publish/update?id=" + e.NoteID); err != nil {
		return "", err
	}
	if _, err := p.Element(`.publish-vue-container[noteid="` + e.NoteID + `"] .ProseMirror`); err != nil {
		return "", errors.New("原笔记编辑器未就绪")
	}
	if _, err := p.Element(updateWidget); err != nil {
		return "", errors.New("未找到原笔记更新控件")
	}
	return e.readEditor(p)
}

const updateWidget = `xhs-publish-btn[is-publish="true"][is-save-draft="false"]`

// 更新页外层组件横跨整行，提交前须核对内部按钮和文案。
func collectionSubmit(p *rod.Page) (*rod.Element, error) {
	widget, err := uniqueVisibleCollectionElement(p, updateWidget)
	if err != nil {
		return nil, err
	}
	disabled, err := widget.Attribute("submit-disabled")
	if err != nil || disabled != nil && *disabled != "false" {
		return nil, errors.New("笔记更新按钮不可用")
	}
	root, err := widget.ShadowRoot()
	if err != nil {
		return nil, err
	}
	buttons, err := root.Elements("button.ce-btn.bg-red:not([disabled])")
	if err != nil || len(buttons) != 1 {
		return nil, errors.New("未找到唯一的更新按钮")
	}
	label, err := buttons[0].Text()
	if err != nil || strings.Join(strings.Fields(label), "") != "发布" {
		return nil, errors.New("更新按钮文字不符")
	}
	return buttons[0], nil
}

// Apply 只在原笔记的编辑器保存一次。提交后另开页面回读，不能以本地选中态判断成功。
func (e CollectionEdit) Apply(ctx context.Context, page *rod.Page) (*CollectionEditResult, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	p := page.Context(ctx).Timeout(145 * time.Second)
	defer p.CancelTimeout()
	owner := p.Timeout(35 * time.Second)
	defer owner.CancelTimeout()
	if err := e.verifyOwner(owner); err != nil {
		return nil, err
	}
	editor := p.Timeout(55 * time.Second)
	defer editor.CancelTimeout()
	before, err := e.open(editor)
	if err != nil {
		return nil, err
	}
	current, err := currentCollection(editor)
	if err != nil {
		return nil, err
	}
	result := &CollectionEditResult{NoteID: e.NoteID, Current: current}
	if e.Preview {
		result.Status = "preview"
		if current == "" {
			opts, _, err := collectionOptions(editor)
			if err != nil {
				return nil, err
			}
			result.Options = opts
		}
		return result, nil
	}
	if current == e.Collection {
		result.Status = "unchanged"
		return result, nil
	}
	if current != "" {
		return nil, fmt.Errorf("笔记已加入其他合集 %q，未更换", current)
	}
	if err := selectPublishCollection(p, e.Collection); err != nil {
		return nil, err
	}
	submit, err := collectionSubmit(p)
	if err != nil {
		return nil, err
	}
	after, err := e.readEditor(p)
	if err != nil {
		return nil, err
	}
	if after != before {
		return nil, errors.New("原笔记正文有变化，未提交")
	}
	if err := checkPublishCollection(p, e.Collection); err != nil {
		return nil, err
	}
	pending := &CollectionEditResult{NoteID: e.NoteID, Status: "unconfirmed", Message: "已尝试提交，未确认保存。请稍后使用 preview 核对，不要重复提交"}
	if err := humanize.ClickChecked(submit.Timeout(6 * time.Second)); err != nil {
		return pending, nil
	}
	waitForCollectionSave(p)
	reader, err := p.Browser().Context(p.GetContext()).Page(proto.TargetCreateTarget{})
	if err != nil {
		return pending, nil
	}
	fresh := reader.Context(p.GetContext()).Timeout(40 * time.Second)
	defer fresh.CancelTimeout()
	if _, err := e.open(fresh); err != nil {
		return pending, nil
	}
	if err := checkPublishCollection(fresh, e.Collection); err != nil {
		return pending, nil
	}
	result.Status = "updated"
	result.Current = e.Collection
	return result, nil
}

func waitForCollectionSave(page *rod.Page) {
	p := page.Timeout(10 * time.Second)
	defer p.CancelTimeout()
	ticker := time.NewTicker(400 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-p.GetContext().Done():
			return
		case <-ticker.C:
			tree, err := (proto.PageGetFrameTree{}).Call(p)
			if err == nil && tree.FrameTree != nil && tree.FrameTree.Frame != nil {
				u, err := url.Parse(tree.FrameTree.Frame.URL)
				if err == nil && u.Host == creatorHost && u.Path != "/publish/update" {
					return
				}
			}
		}
	}
}
