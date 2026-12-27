package xiaohongshu

import (
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/go-rod/rod"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

const (
	collectionTrigger = ".collection-plugin-wrapper .collection-plugin-button"
	collectionLabel   = ".collection-plugin-wrapper .collection-plugin-choose .collection-name"
	collectionMenu    = ".collection-plugin-popover-content"
	collectionChoice  = collectionMenu + " .item .item-label"
)

func validateCollectionName(name string) error {
	if name == "" || strings.TrimSpace(name) != name || strings.IndexFunc(name, unicode.IsControl) >= 0 || name == "选择合集" {
		return errors.New("请提供已有合集的完整名称，首尾不能有空白")
	}
	return nil
}

func uniqueVisibleCollectionElement(p *rod.Page, selector string) (*rod.Element, error) {
	els, err := p.Elements(selector)
	if err != nil {
		return nil, err
	}
	var found *rod.Element
	for _, el := range els {
		visible, err := el.Visible()
		if err != nil {
			return nil, err
		}
		if !visible {
			continue
		}
		if found != nil {
			return nil, errors.New("匹配到多个可见控件")
		}
		found = el
	}
	if found == nil {
		return nil, errors.New("没有可用的控件")
	}
	return found, nil
}

// 空名称只代表明确的「选择合集」状态。控件缺失或状态不明不能当作未加入。
func currentCollection(p *rod.Page) (string, error) {
	selector := collectionTrigger + ", " + collectionLabel
	if _, err := p.Element(selector); err != nil {
		return "", errors.New("当前账号或笔记未显示合集入口")
	}
	el, err := uniqueVisibleCollectionElement(p, selector)
	if err != nil {
		return "", fmt.Errorf("无法确认合集状态: %w", err)
	}
	value, err := el.Property("textContent")
	if err != nil {
		return "", err
	}
	label := strings.TrimSpace(value.Str())
	selected, err := el.Matches(".collection-name")
	if err != nil {
		return "", err
	}
	if !selected && label == "选择合集" {
		return "", nil
	}
	if !selected || validateCollectionName(label) != nil {
		return "", errors.New("无法确认已选合集")
	}
	return label, nil
}

func collectionOptions(p *rod.Page) ([]string, []*rod.Element, error) {
	trigger, err := uniqueVisibleCollectionElement(p, collectionTrigger)
	if err != nil {
		return nil, nil, err
	}
	if err := humanize.ClickChecked(trigger); err != nil {
		return nil, nil, fmt.Errorf("展开合集菜单失败: %w", err)
	}
	if _, err := p.Element(collectionChoice + ", " + collectionMenu + " .d-result, " + collectionMenu + " .empty"); err != nil {
		return nil, nil, errors.New("未读到可选合集，请先在创作中心确认已有合集")
	}
	if _, err := uniqueVisibleCollectionElement(p, collectionMenu); err != nil {
		return nil, nil, err
	}
	labels, err := p.Elements(collectionChoice)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	var entries []*rod.Element
	for _, el := range labels {
		visible, err := el.Visible()
		if err != nil {
			return nil, nil, err
		}
		if !visible {
			continue
		}
		label, err := el.Property("textContent")
		if err != nil {
			return nil, nil, err
		}
		name := strings.TrimSpace(label.Str())
		if name == "" {
			return nil, nil, errors.New("无法读取合集全名")
		}
		names = append(names, name)
		entries = append(entries, el)
	}
	return names, entries, nil
}

func matchCollection(names []string, want string) (int, error) {
	index := -1
	for i, name := range names {
		if name != want {
			continue
		}
		if index != -1 {
			return -1, fmt.Errorf("有多个同名合集 %q，未选择", want)
		}
		index = i
	}
	if index < 0 {
		return -1, fmt.Errorf("未找到已有合集 %q，不会自动创建", want)
	}
	return index, nil
}

// 新笔记和已发布笔记只共用选择器。保存动作由各自的页面负责。
func selectPublishCollection(page *rod.Page, name string) error {
	if name == "" {
		return nil
	}
	if err := validateCollectionName(name); err != nil {
		return err
	}
	p := page.Timeout(15 * time.Second)
	defer p.CancelTimeout()
	current, err := currentCollection(p)
	if err != nil {
		return err
	}
	if current == name {
		return nil
	}
	if current != "" {
		return fmt.Errorf("笔记已加入其他合集 %q，未更换", current)
	}
	names, entries, err := collectionOptions(p)
	if err != nil {
		return err
	}
	index, err := matchCollection(names, name)
	if err != nil {
		return err
	}
	if err := humanize.ClickChecked(entries[index]); err != nil {
		return err
	}
	return checkPublishCollection(p, name)
}

func checkPublishCollection(page *rod.Page, name string) error {
	if name == "" {
		return nil
	}
	p := page.Timeout(4 * time.Second)
	defer p.CancelTimeout()
	if _, err := p.Element(collectionLabel); err != nil {
		return errors.New("未显示已选合集，未提交")
	}
	current, err := currentCollection(p)
	if err != nil || current != name {
		return errors.New("已选合集与目标不符，未提交")
	}
	return nil
}
