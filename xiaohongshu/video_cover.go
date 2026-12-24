package xiaohongshu

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

type coverScope interface {
	Elements(string) (rod.Elements, error)
}
type coverMark [sha256.Size]byte
type coverProof struct{ saved coverMark }

var errCoverAmbiguous = errors.New("封面控件不唯一，已停止以免选择错误")

func coverNode(scope coverScope, selector string, visible bool, labels ...string) (*rod.Element, error) {
	items, err := scope.Elements(selector)
	if err != nil {
		return nil, errors.New("无法读取封面控件")
	}
	var found *rod.Element
	for _, e := range items {
		if visible {
			if ok, err := e.Visible(); err != nil || !ok {
				continue
			}
		}
		if len(labels) > 0 {
			s, err := e.Text()
			if err != nil {
				continue
			}
			match := false
			for _, label := range labels {
				if strings.Join(strings.Fields(s), "") == label {
					match = true
					break
				}
			}
			if !match {
				continue
			}
		}
		if found != nil {
			return nil, errCoverAmbiguous
		}
		found = e
	}
	return found, nil
}

func waitCoverPoll(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return context.Cause(ctx)
	case <-time.After(d):
		return nil
	}
}

func coverWait(page *rod.Page, d time.Duration, reason string, probe func() (bool, error)) error {
	ctx := page.GetContext()
	until := time.Now().Add(d)
	for {
		if err := context.Cause(ctx); err != nil {
			return err
		}
		ok, err := probe()
		if err != nil {
			return err
		}
		if ok {
			return nil
		}
		if time.Now().After(until) {
			return errors.New(reason)
		}
		if err = waitCoverPoll(ctx, 160*time.Millisecond); err != nil {
			return err
		}
	}
}

// 只在封面区域中识别图片，不把头像或其他上传控件当作封面。
func coverPreviewRoot(p *rod.Page) (*rod.Element, error) {
	root, err := coverNode(p, ".cover-plugin-preview", true)
	if err != nil || root != nil {
		return root, err
	}
	root, err = coverNode(p, ".default--ai-cover-layout", true)
	if err != nil || root != nil {
		return root, err
	}
	return coverNode(p, ".default.row", true)
}

func coverDialog(p *rod.Page) (*rod.Element, error) {
	for _, selector := range []string{".main-cover-editor-modal", ".cover-modal", ".d-modal, [role=dialog]"} {
		node, err := coverNode(p, selector, true)
		if err != nil {
			return nil, err
		}
		if node == nil {
			continue
		}
		if selector == ".d-modal, [role=dialog]" {
			text, _ := node.Text()
			if !strings.Contains(text, "设置封面") && !strings.Contains(text, "编辑封面") {
				continue
			}
		}
		return node, nil
	}
	return nil, nil
}

func coverBusy(root *rod.Element) (bool, error) {
	text, _ := root.Text()
	for _, failure := range []string{"上传失败", "上传出错", "格式不支持", "不支持该格式", "处理失败", "保存失败", "图片过大", "重新选择图片后重试"} {
		if strings.Contains(text, failure) {
			return false, errors.New("平台未能处理封面图片")
		}
	}
	for _, busy := range []string{"上传中", "处理中", "保存中"} {
		if strings.Contains(text, busy) {
			return true, nil
		}
	}
	nodes, err := root.Elements(".is-loading,.uploading,.d-loading,[aria-busy=true],.cover-loading")
	if err != nil {
		return true, nil
	}
	for _, n := range nodes {
		if ok, _ := n.Visible(); ok {
			return true, nil
		}
	}
	return false, nil
}

// src 与 CSS 背景均可用作预览标识。忽略临时签名，不在日志中记录媒体地址。
func coverImage(e *rod.Element) coverMark {
	v, err := e.Eval("function(){if(this.tagName==='IMG')return this.complete&&this.naturalWidth>0?(this.currentSrc||this.src):'';return getComputedStyle(this).backgroundImage}")
	if err != nil {
		return coverMark{}
	}
	src := strings.TrimSpace(v.Value.Str())
	if strings.HasPrefix(src, "url(") && strings.HasSuffix(src, ")") {
		src = strings.Trim(src[4:len(src)-1], " \t\n\"'")
	}
	switch {
	case strings.HasPrefix(src, "https://"), strings.HasPrefix(src, "http://"):
		src, _, _ = strings.Cut(src, "?")
		src, _, _ = strings.Cut(src, "#")
	case strings.HasPrefix(src, "blob:"), strings.HasPrefix(src, "data:image/"):
	default:
		return coverMark{}
	}
	return sha256.Sum256([]byte(src))
}

func currentCover(p *rod.Page) (coverMark, error) {
	var zero coverMark
	node, err := coverPreviewRoot(p)
	if err != nil || node == nil {
		return zero, err
	}
	if busy, err := coverBusy(node); busy || err != nil {
		return zero, err
	}
	if mark := coverImage(node); mark != zero {
		return mark, nil
	}
	for _, sel := range []string{".default.row", ".cover > .default", ".default--ai-cover-layout", ".default", "img"} {
		n, err := coverNode(node, sel, true)
		if err != nil {
			return zero, err
		}
		if n != nil {
			if mark := coverImage(n); mark != zero {
				return mark, nil
			}
		}
	}
	return zero, nil
}

// 预览图和接收悬停的蒙层可以是兄弟节点。只移动到预览区域，真正点击仍要求命中编辑按钮。
func hoverVideoPreview(page *rod.Page, node *rod.Element) error {
	target := node.Timeout(4 * time.Second)
	defer target.CancelTimeout()
	if target.ScrollIntoView() != nil {
		return errors.New("无法定位视频封面")
	}
	shape, err := target.Shape()
	if err != nil || shape == nil {
		return errors.New("无法获取封面区域")
	}
	pt := shape.OnePointInside()
	if pt == nil || page.Mouse.MoveTo(*pt) != nil {
		return errors.New("无法展开封面操作")
	}
	return nil
}

func clickCoverControl(node *rod.Element) error {
	target := node.Timeout(5 * time.Second)
	defer target.CancelTimeout()
	return humanize.ClickChecked(target)
}

func coverEntry(p *rod.Page, root *rod.Element) (*rod.Element, error) {
	for _, scope := range []coverScope{root, p} {
		for _, sel := range []string{".cover-edit-entry", ".cover-edit-entry-text"} {
			node, err := coverNode(scope, sel, true)
			if err != nil || node != nil {
				return node, err
			}
			node, err = coverNode(scope, sel, false)
			if err != nil || node != nil {
				return node, err
			}
		}
	}
	for _, sel := range []string{"button,[role=button]", "span", "div:not(:has(button,span,div))"} {
		node, err := coverNode(root, sel, true, "编辑封面", "设置封面", "修改封面", "更换封面")
		if err != nil || node != nil {
			return node, err
		}
	}
	return nil, nil
}

// 部分布局用同一组元素处理悬停与编辑。优先用指针，仅对专用的非提交入口允许语义激活。
func activateCoverEntry(entry *rod.Element) error {
	if visible, _ := entry.Visible(); visible {
		if _, er := entry.Interactable(); er == nil {
			return clickCoverControl(entry)
		}
		label, err := coverNode(entry, ".cover-edit-entry-text", true)
		if err != nil {
			return err
		}
		if label != nil {
			if _, er := label.Interactable(); er == nil {
				return clickCoverControl(label)
			}
		}
	}
	ok, err := entry.Eval(`function(){
   const owner=this.closest('.cover-edit-entry')||this;
   if(!this.isConnected || !this.matches('.cover-edit-entry-text,.cover-edit-entry') ||
      this.closest('a, [inert], [aria-disabled=true], :disabled, .is-disabled, [type=submit]') ||
      (owner.form && owner.type==='submit'))return false;
   const label=(owner.textContent||'').replace(/\s/g,'');
   if(!/编辑封面|设置封面|修改封面|更换封面/.test(label) && !owner.closest('.cover-plugin-preview'))return false;
   this.click();return true;
 }`)
	if err != nil || !ok.Value.Bool() {
		return errors.New("无法定位可用的编辑封面操作")
	}
	return nil
}

func openCover(p *rod.Page) (*rod.Element, error) {
	root, err := coverPreviewRoot(p)
	if err != nil || root == nil {
		return nil, errors.New("未找到唯一的视频封面区域")
	}

	var entry *rod.Element
	var last *rod.Element
	for _, sel := range []string{".default--ai-cover-layout", ".default.row", ".cover > .default", ".default", ""} {
		hover := root
		if sel != "" {
			hover, err = coverNode(root, sel, true)
			if err == errCoverAmbiguous {
				continue
			}
			if err != nil {
				return nil, err
			}
			if hover == nil {
				continue
			}
		}
		if hoverVideoPreview(p, hover) != nil {
			continue
		}
		start := time.Now()
		for time.Since(start) < 950*time.Millisecond {
			if err := waitCoverPoll(p.GetContext(), 140*time.Millisecond); err != nil {
				return nil, err
			}
			fresh, e := coverPreviewRoot(p)
			if e != nil {
				return nil, e
			}
			if fresh == nil {
				continue
			}
			root = fresh
			candidate, e := coverEntry(p, root)
			if e != nil {
				return nil, e
			}
			if candidate != nil {
				last = candidate
				if visible, _ := candidate.Visible(); visible {
					entry = candidate
					break
				}
			}
		}
		if entry != nil || last != nil {
			break
		}
	}

	if entry == nil {
		entry = last
	}
	if entry == nil {
		return nil, errors.New("封面预览未提供编辑按钮")
	}

	if err = activateCoverEntry(entry); err != nil {
		return nil, errors.New("编辑封面按钮不可用")
	}

	var dialog *rod.Element
	err = coverWait(p, 9*time.Second, "封面编辑器未打开", func() (bool, error) {
		d, err := coverDialog(p)
		dialog = d
		return d != nil, err
	})
	return dialog, err
}

func coverInput(p *rod.Page, dialog *rod.Element) (*rod.Element, error) {
	var input *rod.Element
	legacy := false
	start := time.Now()
	err := coverWait(p, 12*time.Second, "未找到封面图片上传框", func() (bool, error) {
		var err error
		input, err = coverNode(dialog, "input[type=file][aria-label='上传封面图片']", false)
		if err != nil {
			return false, err
		}
		if input == nil && time.Since(start) > time.Second {
			input, err = coverNode(dialog, "input[type=file][accept*='image' i],input[type=file][accept*='.jpg' i],input[type=file][accept*='.png' i]", false)
			if err != nil {
				return false, err
			}
			if input == nil && !legacy {
				tab, e := coverNode(dialog, "button,[role=tab],.upload-tab,.tab-item", true, "上传封面", "上传图片")
				if e != nil {
					return false, e
				}
				if tab != nil {
					if clickCoverControl(tab) != nil {
						return false, errors.New("无法切换到本地封面上传")
					}
					legacy = true
				}
			}
		}
		if input == nil {
			return false, nil
		}
		if disabled, e := input.Property("disabled"); e != nil || disabled.Bool() {
			return false, nil
		}
		accept, _ := input.Attribute("accept")
		if accept != nil && strings.Contains(strings.ToLower(*accept), "video") {
			return false, errors.New("封面控件类型不匹配")
		}
		return true, nil
	})
	return input, err
}

// 等待本次选择产生新的图片。已经存在的视频帧或已启用的完成按钮都不能单独证明上传成功。
func coverThumbnails(dialog *rod.Element) (map[coverMark]bool, error) {
	nodes, err := dialog.Elements(".uploaded-thumbnail-img,.uploaded-thumbnail img,.upload-preview img,.uploaded-image img,.cover-upload-preview,.cover-upload-preview img,.upload-thumbnail img")
	if err != nil {
		return nil, errors.New("无法核对编辑器内的封面预览")
	}
	set := make(map[coverMark]bool)
	for _, n := range nodes {
		if ok, _ := n.Visible(); ok {
			if mark := coverImage(n); mark != (coverMark{}) {
				set[mark] = true
			}
		}
	}
	return set, nil
}

func waitCoverReady(p *rod.Page, dialog *rod.Element, previous map[coverMark]bool) (*rod.Element, error) {
	var confirm *rod.Element
	var last coverMark
	var since time.Time
	err := coverWait(p, 30*time.Second, "封面图片未就绪，无法确认上传结果", func() (bool, error) {
		if ok, err := dialog.Visible(); err != nil || !ok {
			return false, errors.New("封面编辑器意外关闭")
		}
		if busy, err := coverBusy(dialog); busy || err != nil {
			last = coverMark{}
			return false, err
		}
		set, err := coverThumbnails(dialog)
		if err != nil {
			return false, err
		}
		if last == (coverMark{}) || !set[last] {
			last = coverMark{}
			for mark := range set {
				if !previous[mark] {
					last = mark
					break
				}
			}
			since = time.Now()
		}
		if last == (coverMark{}) || time.Since(since) < 550*time.Millisecond {
			return false, nil
		}
		for _, sel := range []string{".bottom-content button", ".btn-confirm", "button, .d-button, [role=button]", ".bottom-content span, .bottom-content div:not(:has(div,span))"} {
			confirm, err = coverNode(dialog, sel, true, "完成", "确认", "确定")
			if err != nil {
				return false, err
			}
			if confirm != nil {
				break
			}
		}
		if confirm == nil {
			return false, nil
		}
		disabled, err := confirm.Matches(":disabled, [aria-disabled=true],.disabled,.is-disabled,.is-loading")
		return err == nil && !disabled, nil
	})
	return confirm, err
}

func applyVideoCover(page *rod.Page, cover *VideoCover) (*coverProof, error) {
	if cover == nil {
		return nil, nil
	}
	p := page.Timeout(80 * time.Second)
	defer p.CancelTimeout()

	var before coverMark
	if err := coverWait(p, 8*time.Second, "无法确认原始视频封面", func() (bool, error) {
		m, err := currentCover(p)
		before = m
		return m != (coverMark{}), err
	}); err != nil {
		return nil, err
	}
	dialog, err := openCover(p)
	if err != nil {
		return nil, err
	}

	input, err := coverInput(p, dialog)
	if err != nil {
		return nil, err
	}
	old, err := coverThumbnails(dialog)
	if err != nil {
		return nil, err
	}
	path, cleanup, err := cover.snapshot()
	if err != nil {
		return nil, err
	}
	defer cleanup()

	if err = input.SetFiles([]string{path}); err != nil {
		return nil, errors.New("选择本地封面失败")
	}
	confirm, err := waitCoverReady(p, dialog, old)
	if err != nil {
		return nil, err
	}

	if clickCoverControl(confirm) != nil {
		return nil, errors.New("无法确认封面编辑结果")
	}

	var stable coverMark
	var since time.Time
	err = coverWait(p, 25*time.Second, "保存后封面预览未更新，无法确认应用", func() (bool, error) {
		if modal, err := coverDialog(p); modal != nil || err != nil {
			if err != nil {
				return false, err
			}
			_, err = coverBusy(modal)
			return false, err
		}
		now, err := currentCover(p)
		if err != nil {
			return false, err
		}
		if now == (coverMark{}) || now == before {
			stable = coverMark{}
			return false, nil
		}
		if now != stable {
			stable = now
			since = time.Now()
		}
		return time.Since(since) >= 550*time.Millisecond, nil
	})
	if err != nil {
		return nil, err
	}

	return &coverProof{saved: stable}, nil
}

func (proof *coverProof) check(page *rod.Page) error {
	p := page.Timeout(4 * time.Second)
	defer p.CancelTimeout()
	modal, err := coverDialog(p)
	if err != nil || modal != nil {
		return errors.New("封面编辑窗口仍在，已取消提交")
	}
	m, err := currentCover(p)
	if err != nil || m == (coverMark{}) || m != proof.saved {
		return errors.New("提交前封面已变化或无法核对，已取消提交")
	}
	return nil
}
