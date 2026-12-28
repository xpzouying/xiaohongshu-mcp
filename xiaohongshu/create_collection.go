package xiaohongshu

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf16"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// CollectionRequest 借用本人已发布笔记的编辑页进入创建弹窗，不提交编辑器。
type CollectionRequest struct {
	Name, NoteID, ExpectedTitle string
	Confirm                     bool
}

type CollectionResult struct {
	Name             string `json:"name"`
	Status           string `json:"status"`
	NoteInCollection bool   `json:"note_in_collection"`
	Message          string `json:"message,omitempty"`
}

var (
	collectionEntryID  = regexp.MustCompile("^[0-9a-f]{24}$")
	creatingCollection sync.Mutex
)

const (
	authorEntry    = ".collection-plugin-wrapper .collection-plugin-button"
	authorSelected = ".collection-plugin-wrapper .collection-plugin-choose .collection-name"
	authorMenu     = ".collection-plugin-popover-content"
	authorDialog   = ".d-modal:has(.create-collection-form)"
	authorName     = authorDialog + " .create-collection-form .create-collection-input input"
)

func (r CollectionRequest) Validate() error {
	if !collectionEntryID.MatchString(r.NoteID) || strings.TrimSpace(r.ExpectedTitle) == "" {
		return errors.New("请提供本人笔记的 24 位小写十六进制 ID 和当前完整标题")
	}
	// 浏览器的 maxlength 按 UTF-16 码元计数。
	if r.Name == "" || r.Name == "选择合集" || strings.TrimSpace(r.Name) != r.Name ||
		strings.IndexFunc(r.Name, unicode.IsControl) >= 0 || len(utf16.Encode([]rune(r.Name))) > 20 {
		return errors.New("合集名需为 1 到 20 个字符，不能含控制字符或首尾空白")
	}
	return nil
}

func onlyAuthorControl(p *rod.Page, selector string) (*rod.Element, error) {
	els, err := p.Elements(selector)
	if err != nil {
		return nil, err
	}
	var found *rod.Element
	for _, e := range els {
		visible, err := e.Visible()
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		if found != nil {
			return nil, errors.New("有多个可见的合集控件")
		}
		found = e
	}
	if found == nil {
		return nil, errors.New("未找到可用的合集控件")
	}
	return found, nil
}

func (r CollectionRequest) checkEditor(p *rod.Page) error {
	tree, err := (proto.PageGetFrameTree{}).Call(p)
	if err != nil || tree.FrameTree == nil || tree.FrameTree.Frame == nil {
		return errors.New("无法核对编辑页")
	}
	u, err := url.Parse(tree.FrameTree.Frame.URL)
	if err != nil || u.Scheme != "https" || u.Host != creatorHost || u.User != nil || u.EscapedPath() != "/publish/update" {
		return errors.New("请确认已登录且能编辑该笔记")
	}
	args, err := url.ParseQuery(u.RawQuery)
	if err != nil || len(args["id"]) != 1 || args.Get("id") != r.NoteID {
		return errors.New("编辑页笔记 ID 不符")
	}
	title, err := onlyAuthorControl(p, `.publish-vue-container[noteid="`+r.NoteID+`"] input[placeholder*="标题"]`)
	if err != nil {
		return fmt.Errorf("无法核对原笔记标题: %w", err)
	}
	value, err := title.Property("value")
	if err != nil || value.Str() != r.ExpectedTitle {
		return errors.New("笔记标题与 expected_title 不一致")
	}
	return nil
}

// 仅依据持久化的已选状态或完整菜单里的唯一同名项判断存在。
func (r CollectionRequest) inspect(p *rod.Page) (exists, joined bool, err error) {
	if err = p.Navigate("https://" + creatorHost + "/publish/update?id=" + r.NoteID); err != nil {
		return
	}
	selector := authorEntry + ", " + authorSelected
	if _, err = p.Element(selector); err != nil {
		return false, false, errors.New("未找到合集入口，请核对笔记和创作中心登录状态")
	}
	if err = r.checkEditor(p); err != nil {
		return
	}
	control, err := onlyAuthorControl(p, selector)
	if err != nil {
		return false, false, err
	}
	label, err := control.Text()
	if err != nil {
		return false, false, err
	}
	selected, err := control.Matches(".collection-name")
	if err != nil {
		return false, false, err
	}
	if selected {
		if strings.TrimSpace(label) == r.Name {
			return true, true, nil
		}
		return false, false, errors.New("入口笔记已属于其他合集，请换用未归类的笔记")
	}
	if strings.TrimSpace(label) != "选择合集" {
		return false, false, errors.New("未识别合集入口")
	}
	if err = humanize.ClickChecked(control); err != nil {
		return
	}
	ready := authorMenu + " .item .item-label, " + authorMenu + " .empty, " + authorMenu + " .d-result"
	if _, err = p.Element(ready); err != nil {
		return false, false, errors.New("无法确认合集列表已加载")
	}
	if _, err = onlyAuthorControl(p, authorMenu); err != nil {
		return
	}
	items, err := p.Elements(authorMenu + " .item .item-label")
	if err != nil {
		return false, false, err
	}
	count := 0
	for _, item := range items {
		text, err := item.Property("textContent")
		if err != nil || strings.TrimSpace(text.Str()) == "" {
			return false, false, errors.New("无法核对合集全名")
		}
		if strings.TrimSpace(text.Str()) == r.Name {
			count++
		}
	}
	if count > 1 {
		return false, false, errors.New("已有多个同名合集，未创建")
	}
	if count == 1 {
		return true, false, nil
	}
	if len(items) == 0 {
		empty, err := onlyAuthorControl(p, authorMenu+" .empty, "+authorMenu+" .d-result")
		if err != nil {
			return false, false, errors.New("合集列表状态不明")
		}
		msg, err := empty.Text()
		if err != nil || (!strings.Contains(msg, "暂无合集") && !strings.Contains(msg, "还没有合集")) {
			return false, false, errors.New("无法确认合集列表为空")
		}
	}
	return false, false, nil
}

func authorButton(p *rod.Page, selector, label string) (*rod.Element, error) {
	button, err := onlyAuthorControl(p, selector)
	if err != nil {
		return nil, err
	}
	text, err := button.Text()
	if err != nil || strings.TrimSpace(text) != label {
		return nil, errors.New("合集操作按钮文字不符")
	}
	return button, nil
}

func (r CollectionRequest) prepare(p *rod.Page) (*rod.Element, error) {
	opener, err := authorButton(p, authorMenu+" .popover-footer", "创建合集")
	if err != nil {
		return nil, err
	}
	if err = humanize.ClickChecked(opener); err != nil {
		return nil, err
	}
	if _, err := p.Element(authorName); err != nil {
		return nil, errors.New("未显示创建合集表单")
	}
	input, err := onlyAuthorControl(p, authorName)
	if err != nil {
		return nil, err
	}
	value, err := input.Property("value")
	if err != nil || value.Str() != "" {
		return nil, errors.New("合集名称输入框非空，未覆盖")
	}
	// 等弹窗过渡结束再输入，避免在控件替换或移动中点击。
	if err := input.WaitStable(300 * time.Millisecond); err != nil {
		return nil, err
	}
	if err := humanize.Type(p.GetContext(), input, r.Name); err != nil {
		return nil, err
	}
	if err := r.checkEditor(p); err != nil {
		return nil, err
	}
	button, err := authorButton(p, authorDialog+" .footer button.create-btn:not([disabled])", "创建并加入")
	if err != nil {
		return nil, err
	}
	if err := button.WaitStable(300 * time.Millisecond); err != nil {
		return nil, err
	}
	input, err = onlyAuthorControl(p, authorName)
	if err != nil {
		return nil, err
	}
	value, err = input.Property("value")
	if err != nil || value.Str() != r.Name {
		return nil, errors.New("弹窗中的合集名与请求不一致")
	}
	return button, nil
}

// Apply 最多点击一次创建按钮。创建后不以弹窗消失或编辑器临时选中态作为成功依据。
func (r CollectionRequest) Apply(ctx context.Context, page *rod.Page) (*CollectionResult, error) {
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if r.Confirm {
		if !creatingCollection.TryLock() {
			return nil, errors.New("正在创建其他合集，请稍后先预览")
		}
		defer creatingCollection.Unlock()
	}
	p := page.Context(ctx).Timeout(140 * time.Second)
	defer p.CancelTimeout()
	exists, joined, err := r.inspect(p)
	if err != nil {
		return nil, err
	}
	result := &CollectionResult{Name: r.Name, Status: "preview", NoteInCollection: joined}
	if exists {
		result.Status = "exists"
		return result, nil
	}
	if !r.Confirm {
		if _, err := authorButton(p, authorMenu+" .popover-footer", "创建合集"); err != nil {
			return nil, err
		}
		return result, nil
	}
	button, err := r.prepare(p)
	if err != nil {
		return nil, err
	}
	result.Status = "unconfirmed"
	const verifyOnly = "请用 confirm=false 预览核实，不要重复提交。"
	result.Message = "未确认创建结果。" + verifyOnly
	click := button.Timeout(20 * time.Second)
	defer click.CancelTimeout()
	if err := humanize.ClickChecked(click); err != nil {
		result.Message = "创建按钮点击未确认。" + verifyOnly
		return result, nil
	}
	// 等待保存完成，随后使用独立页面读取服务器返回的合集。
	wait := p.Timeout(12 * time.Second)
	defer wait.CancelTimeout()
	if err := button.Context(wait.GetContext()).WaitInvisible(); err != nil {
		result.Message = "创建弹窗未确认关闭。" + verifyOnly
	}
	reader, err := p.Browser().Context(ctx).Page(proto.TargetCreateTarget{})
	if err != nil {
		return result, nil
	}
	fresh := reader.Context(ctx).Timeout(90 * time.Second)
	defer fresh.CancelTimeout()
	exists, joined, err = r.inspect(fresh)
	if err != nil {
		result.Message = "新页面无法核对合集。" + verifyOnly
		return result, nil
	}
	if !exists {
		return result, nil
	}
	return &CollectionResult{Name: r.Name, Status: "created", NoteInCollection: joined}, nil
}
