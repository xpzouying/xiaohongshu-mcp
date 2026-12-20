package xiaohongshu

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/sirupsen/logrus"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// CommentFeedAction 表示 Feed 评论动作
type CommentFeedAction struct {
	page *rod.Page
}

// NewCommentFeedAction 创建 Feed 评论动作
func NewCommentFeedAction(page *rod.Page) *CommentFeedAction {
	return &CommentFeedAction{page: page}
}

// PostComment 发表评论到 Feed
func (f *CommentFeedAction) PostComment(ctx context.Context, feedID, xsecToken, content string) error {
	// 不使用 Context(ctx)，避免继承外部 context 的超时
	page := f.page.Timeout(60 * time.Second)

	url := makeFeedDetailURL(feedID, xsecToken)
	logrus.Infof("打开 feed 详情页: %s", url)

	// 导航到详情页
	page.MustNavigate(url)
	waitFeedPageReady(page)
	humanize.Delay(ctx, humanize.AfterNavigate)

	// 检测页面是否可访问
	if err := checkPageAccessible(page); err != nil {
		return err
	}

	elem, err := page.Element("div.input-box div.content-edit span")
	if err != nil {
		logrus.Warnf("Failed to find comment input box: %v", err)
		return fmt.Errorf("未找到评论输入框，该帖子可能不支持评论或网页端不可访问: %w", err)
	}

	if err := humanize.Click(elem); err != nil {
		logrus.Warnf("Failed to click comment input box: %v", err)
		return fmt.Errorf("无法点击评论输入框: %w", err)
	}
	humanize.Delay(ctx, humanize.AfterClick)

	elem2, err := page.Element("div.input-box div.content-edit p.content-input")
	if err != nil {
		logrus.Warnf("Failed to find comment input field: %v", err)
		return fmt.Errorf("未找到评论输入区域: %w", err)
	}

	if err := humanize.Type(ctx, elem2, content); err != nil {
		logrus.Warnf("Failed to input comment content: %v", err)
		return fmt.Errorf("无法输入评论内容: %w", err)
	}

	humanize.Delay(ctx, humanize.AfterType)

	previous, err := renderedCommentItems(page)
	if err != nil {
		return fmt.Errorf("提交前读取已渲染评论失败: %w", err)
	}

	if err := submitFeedComment(elem2); err != nil {
		return err
	}

	humanize.Delay(ctx, humanize.AfterClick)

	// 就地校验：提交后评论应在评论区渲染出现；未出现则判定失败，避免假成功。
	if !waitCommentRendered(page, feedID, content, previous, 4*time.Second) {
		logrus.Warnf("评论提交后未在评论区渲染，判定未成功: feed=%s", feedID)
		return fmt.Errorf("评论未确认成功：提交后未在评论区出现（可能账号被限制或发送失败），feed: %s", feedID)
	}

	logrus.Infof("Comment posted and verified to feed: %s", feedID)
	return nil
}

// submitFeedComment 只点击当前输入框所属编辑器的提交按钮。
func submitFeedComment(input *rod.Element) error {
	editor := input.Timeout(8 * time.Second)
	defer editor.CancelTimeout()

	composers, err := editor.Parents("div.engage-bar")
	if err != nil {
		return fmt.Errorf("查找评论编辑器失败: %w", err)
	}
	if len(composers) == 0 {
		return fmt.Errorf("未找到评论编辑器")
	}
	submit, err := composers[0].Element("div.bottom button.submit")
	if err != nil {
		return fmt.Errorf("未找到评论编辑器的提交按钮: %w", err)
	}
	if err := humanize.ClickChecked(submit); err != nil {
		return fmt.Errorf("无法点击评论提交按钮: %w", err)
	}
	return nil
}

// renderedCommentItems 只记录当前评论区已有的评论，避免把相同的历史评论判为本次提交。
func renderedCommentItems(page *rod.Page) (map[string]*rod.Element, error) {
	items, err := page.Elements(`.comments-container .comment-item[id^="comment-"]`)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*rod.Element, len(items))
	for _, item := range items {
		id, err := item.Attribute("id")
		if err != nil {
			return nil, err
		}
		if id != nil {
			byID[strings.TrimPrefix(*id, "comment-")] = item
		}
	}
	return byID, nil
}

func commentRendered(page *rod.Page, feedID, content string, previous map[string]*rod.Element) bool {
	items, err := renderedCommentItems(page)
	if err != nil {
		return false
	}
	visible := make(map[string]bool)
	for id, item := range items {
		if _, existed := previous[id]; existed {
			continue
		}
		has, body, err := item.Has(":scope > .comment-inner-container > .right > .content .note-text")
		if err != nil || !has {
			continue
		}
		isVisible, err := body.Visible()
		if err != nil || !isVisible {
			continue
		}
		text, err := body.Text()
		if err != nil {
			continue
		}
		if strings.TrimSpace(text) == content {
			hasImage, _, err := body.Has("img")
			if err == nil && !hasImage {
				return true
			}
		}
		visible[id] = true
	}
	if len(visible) == 0 {
		return false
	}

	// 表情图片没有文字标识。用同一条已渲染评论的 ID 对回页面数据，核对含表情码的原文。
	details, err := readFeedDetailState(page, feedID)
	return err == nil && containsRenderedComment(details.Comments.List, visible, content)
}

func containsRenderedComment(comments []Comment, visible map[string]bool, content string) bool {
	for _, comment := range comments {
		if visible[comment.ID] && strings.TrimSpace(comment.Content) == content {
			return true
		}
		if containsRenderedComment(comment.SubComments, visible, content) {
			return true
		}
	}
	return false
}

func waitCommentRendered(page *rod.Page, feedID, content string, previous map[string]*rod.Element, timeout time.Duration) bool {
	check := page.Timeout(timeout)
	defer check.CancelTimeout()
	content = strings.TrimSpace(content)
	if content == "" {
		return false
	}
	for {
		if commentRendered(check, feedID, content, previous) {
			return true
		}
		select {
		case <-check.GetContext().Done():
			return false
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// ReplyToComment 回复指定评论
func (f *CommentFeedAction) ReplyToComment(ctx context.Context, feedID, xsecToken, commentID, userID, content string) error {
	// 增加超时时间，因为需要滚动查找评论
	// 注意：不使用 Context(ctx)，避免继承外部 context 的超时
	page := f.page.Timeout(5 * time.Minute)
	url := makeFeedDetailURL(feedID, xsecToken)
	logrus.Infof("打开 feed 详情页进行回复: %s", url)

	// 导航到详情页
	page.MustNavigate(url)
	waitFeedPageReady(page)
	humanize.Delay(ctx, humanize.AfterNavigate)

	// 检测页面是否可访问
	if err := checkPageAccessible(page); err != nil {
		return err
	}

	time.Sleep(2 * time.Second)

	// 使用 Go 实现的查找逻辑
	commentEl, err := findCommentElement(ctx, page, commentID, userID)
	if err != nil {
		return fmt.Errorf("无法找到评论: %w", err)
	}

	// 滚动到评论位置
	logrus.Info("滚动到评论位置...")
	commentEl.MustScrollIntoView()
	humanize.Delay(ctx, humanize.BetweenScroll)

	logrus.Info("准备点击回复按钮")

	// 查找并点击回复按钮
	replyBtn, err := commentEl.Element(".right .interactions .reply")
	if err != nil {
		return fmt.Errorf("无法找到回复按钮: %w", err)
	}

	if err := humanize.Click(replyBtn); err != nil {
		return fmt.Errorf("点击回复按钮失败: %w", err)
	}

	humanize.Delay(ctx, humanize.AfterClick)

	// 查找回复输入框
	inputEl, err := page.Element("div.input-box div.content-edit p.content-input")
	if err != nil {
		return fmt.Errorf("无法找到回复输入框: %w", err)
	}

	// 输入内容
	if err := humanize.Type(ctx, inputEl, content); err != nil {
		return fmt.Errorf("输入回复内容失败: %w", err)
	}

	humanize.Delay(ctx, humanize.AfterType)

	// 查找并点击提交按钮
	previous, err := renderedCommentItems(page)
	if err != nil {
		return fmt.Errorf("提交前读取已渲染评论失败: %w", err)
	}

	if err := submitFeedComment(inputEl); err != nil {
		return err
	}

	humanize.Delay(ctx, humanize.AfterClick)

	// 就地校验：回复应在评论区渲染出现，否则判定未成功。
	if !waitCommentRendered(page, feedID, content, previous, 4*time.Second) {
		logrus.Warnf("回复提交后未在评论区渲染，判定未成功: feed=%s", feedID)
		return fmt.Errorf("回复未确认成功：提交后未在评论区出现（可能账号被限制或发送失败）")
	}

	logrus.Infof("回复评论成功并已确认")
	return nil
}

// findCommentElement 滚动查找指定评论：提供 commentID 时精确匹配，仅未提供时按 userID 匹配。
// 二级评论折叠在「展开 N 条回复」后面，未展开时不在 DOM 里，因此查找过程中要展开。
func findCommentElement(ctx context.Context, page *rod.Page, commentID, userID string) (*rod.Element, error) {
	logrus.Infof("开始查找评论 - commentID: %s, userID: %s", commentID, userID)

	scrollToCommentsArea(page)
	humanize.Delay(ctx, humanize.BetweenScroll)

	lastCommentCount := 0
	stagnantChecks := 0
	expandRounds := 0
	deadline := time.Now().Add(maxSearchDuration)

	// attempt 只数下滚，展开不计入，由 deadline 收口。
	for attempt := 0; attempt < maxSearchScrolls; {
		if time.Now().After(deadline) {
			logrus.Warnf("查找超过 %s，停止", maxSearchDuration)
			return nil, fmt.Errorf("评论区过大，%s 内未找到目标评论 (commentID: %s, userID: %s)",
				maxSearchDuration, commentID, userID)
		}

		// 1. 先查已渲染的评论
		if el := lookupComment(page, commentID, userID); el != nil {
			logrus.Infof("✓ 找到目标评论（下滚 %d 次）", attempt)
			return el, nil
		}

		// 2. 展开视野里的楼中楼后再查一次
		if expandRounds < maxExpandRounds {
			if expanded := expandNearbyReplies(ctx, page); expanded > 0 {
				expandRounds++
				humanize.Delay(ctx, humanize.Reading)

				if el := lookupComment(page, commentID, userID); el != nil {
					logrus.Infof("✓ 展开楼中楼后找到目标评论（下滚 %d 次）", attempt)
					return el, nil
				}

				continue
			}
		}
		expandRounds = 0
		attempt++

		// 3. 到底则不再加载
		if checkEndContainer(page) {
			logrus.Info("已到达评论底部，未找到目标评论")
			break
		}

		// 4. 评论数停滞说明加载不动了
		currentCount := getCommentCount(page)
		if currentCount != lastCommentCount {
			lastCommentCount = currentCount
			stagnantChecks = 0
		} else {
			stagnantChecks++
			if stagnantChecks >= 10 {
				logrus.Info("评论数量停滞，停止查找")
				break
			}
		}

		// 5. 滚到最后一条评论再继续下滚，触发懒加载
		if currentCount > 0 {
			if elements, err := page.Timeout(2 * time.Second).Elements(".comment-item"); err == nil && len(elements) > 0 {
				if err := elements[len(elements)-1].ScrollIntoView(); err != nil {
					logrus.Debugf("滚动到最后一条评论失败: %v", err)
				}
			}
			humanize.Delay(ctx, humanize.BetweenScroll)
		}

		humanScroll(ctx, page, "normal", false, 1)
		humanize.Delay(ctx, humanize.BetweenScroll)
	}

	return nil, fmt.Errorf("未找到评论 (commentID: %s, userID: %s)", commentID, userID)
}

// lookupComment 在当前已渲染的评论里查找目标，找不到返回 nil。
func lookupComment(page *rod.Page, commentID, userID string) *rod.Element {
	return lookupCommentTarget(commentID, userID,
		func(id string) *rod.Element {
			if el, err := page.Timeout(2 * time.Second).Element(fmt.Sprintf("#comment-%s", id)); err == nil {
				return el
			}
			return nil
		},
		func(id string) *rod.Element {
			// 一级和二级评论都带 .comment-item；.parent-comment 会把整个楼层一起匹配上。
			elements, err := page.Timeout(2 * time.Second).Elements(".comment-item")
			if err != nil {
				return nil
			}
			for _, el := range elements {
				if userEl, err := el.Timeout(500 * time.Millisecond).Element(fmt.Sprintf(`[data-user-id="%s"]`, id)); err == nil && userEl != nil {
					return el
				}
			}
			return nil
		})
}

// lookupCommentTarget 将评论定位策略与页面查询分开。
func lookupCommentTarget(commentID, userID string, findByID, findByUserID func(string) *rod.Element) *rod.Element {
	if commentID != "" {
		// 同一用户可能有多条评论；ID 未命中时留给上层展开、滚动后重查，不能按用户兜底。
		return findByID(commentID)
	}
	if userID != "" {
		return findByUserID(userID)
	}
	return nil
}
