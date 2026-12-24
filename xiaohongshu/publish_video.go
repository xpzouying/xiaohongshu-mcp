package xiaohongshu

import (
	"context"
	"log/slog"
	"os"
	"time"

	"github.com/go-rod/rod"
	"github.com/pkg/errors"
	"github.com/xpzouying/xiaohongshu-mcp/humanize"
)

// PublishVideoContent 发布视频内容
type PublishVideoContent struct {
	Title         string
	Content       string
	Tags          []string
	VideoPath     string
	ScheduleTime  *time.Time // 定时发布时间，nil 表示立即发布
	IsOriginal    bool       // 是否声明原创
	IsAIGenerated bool       // 是否声明内容含AI合成
	Visibility    string     // 可见范围: "公开可见"(默认), "仅自己可见", "仅互关好友可见"
	Products      []string   // 商品关键词列表，用于绑定带货商品
}

// NewPublishVideoAction 进入发布页并切换到"上传视频"
func NewPublishVideoAction(page *rod.Page) (*PublishAction, error) {
	return newPublishAction(page, "上传视频")
}

// PublishVideo 上传视频并提交
func (p *PublishAction) PublishVideo(ctx context.Context, content PublishVideoContent) (err error) {
	if content.VideoPath == "" {
		return errors.New("视频不能为空")
	}

	ctx, stop := context.WithTimeout(ctx, 5*time.Minute)
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	attempt := &videoAttempt{stage: "select_file"}
	ctx = context.WithValue(ctx, videoKey{}, attempt)
	page := p.page.Context(ctx)
	watchVideo(ctx, page, cancel)
	defer func() {
		if err != nil {
			if cause := context.Cause(ctx); cause != nil {
				err = cause
			}
			err = attempt.failure(err)
		}
	}()
	videoPhase(ctx, "select_file")

	if err := uploadVideo(page, content.VideoPath); err != nil {
		return errors.Wrap(err, "小红书上传视频失败")
	}

	if err := submitPublishVideo(ctx, page, content.Title, content.Content, content.Tags, content.ScheduleTime, content.IsOriginal, content.IsAIGenerated, content.Visibility, content.Products); err != nil {
		return errors.Wrap(err, "小红书发布失败")
	}
	return nil
}

// uploadVideo 上传单个本地视频
func uploadVideo(page *rod.Page, videoPath string) error {
	pp := page.Timeout(5 * time.Minute)
	defer pp.CancelTimeout()

	if _, err := os.Stat(videoPath); os.IsNotExist(err) {
		return errors.Wrapf(err, "视频文件不存在: %s", videoPath)
	}

	// 寻找文件上传输入框（与图文一致的 class，或退回到 input[type=file]）
	picker := pp.Timeout(15 * time.Second)
	defer picker.CancelTimeout()
	found, fileInput, err := picker.Has(".upload-input")
	if err == nil && !found {
		fileInput, err = picker.Element("input[type=file]")
	}
	if err != nil {
		return errors.Wrap(err, "未找到视频上传输入框")
	}

	if err := fileInput.SetFiles([]string{videoPath}); err != nil {
		return errors.Wrap(err, "选择视频失败")
	}
	videoPhase(pp.GetContext(), "wait_video")

	// 对于视频，等待发布按钮变为可点击即表示处理完成
	_, err = waitForPublishButtonClickable(pp, 5*time.Minute)
	if err != nil {
		return err
	}
	slog.Info("视频上传/处理完成，发布按钮可点击")
	return nil
}

// submitPublishVideo 填写标题、正文、标签并点击发布（等待按钮可点击后再提交）
func submitPublishVideo(ctx context.Context, page *rod.Page, title, content string, tags []string, scheduleTime *time.Time, isOriginal bool, isAIGenerated bool, visibility string, products []string) error {
	// 标题
	videoPhase(ctx, "title")
	titleElem, err := page.Element("div.d-input input")
	if err != nil {
		return errors.Wrap(err, "查找标题输入框失败")
	}
	if err := humanize.Type(ctx, titleElem, title); err != nil {
		return errors.Wrap(err, "输入标题失败")
	}
	humanize.Delay(ctx, humanize.AfterType)

	// 正文 + 标签
	videoPhase(ctx, "body")
	contentElem, err := getContentElement(page, contentElemTimeout)
	if err != nil {
		return err
	}
	if err := humanize.Type(ctx, contentElem, content); err != nil {
		return errors.Wrap(err, "输入正文失败")
	}
	tryRefocusTitle(page)
	if len(tags) > 0 {
		if err := startEditorTail(contentElem); err != nil {
			return err
		}
	}
	videoPhase(ctx, "tags")
	if err := inputTags(ctx, contentElem, tags); err != nil {
		return err
	}

	humanize.Delay(ctx, humanize.AfterType)

	videoPhase(ctx, "options")
	// 处理定时发布
	if scheduleTime != nil {
		if err := setSchedulePublish(ctx, page, *scheduleTime); err != nil {
			return errors.Wrap(err, "设置定时发布失败")
		}
		slog.Info("定时发布设置完成", "schedule_time", scheduleTime.Format("2006-01-02 15:04"))
	}

	// 设置可见范围
	if err := setVisibility(page, visibility); err != nil {
		return errors.Wrap(err, "设置可见范围失败")
	}

	// 处理原创声明：显式请求了原创但设置失败 → 报错中止，不静默发成非原创（避免"以为原创其实不是"）
	if isOriginal {
		if err := setOriginal(page); err != nil {
			return errors.Wrap(err, "设置原创声明失败（已请求原创，中止发布）")
		}
		slog.Info("已声明原创")
	}

	// 处理 AI 内容声明：显式请求了 AI 声明但设置失败 → 报错中止，避免漏标被限流
	if isAIGenerated {
		videoPhase(ctx, "ai_declaration")
		if err := setAIDeclaration(page); err != nil {
			return errors.Wrap(err, "设置AI内容声明失败（已请求声明AI合成内容，中止发布）")
		}
		slog.Info("已声明笔记含AI合成内容")
	}

	// 绑定商品
	if err := bindProducts(ctx, page, products); err != nil {
		return errors.Wrap(err, "绑定商品失败")
	}

	if err := clickPublishButton(page); err != nil {
		return err
	}

	// 校验发布真的成功（成功跳转离开发布页），未跳转判失败——消除假成功
	videoPhase(ctx, "confirm")
	return waitPublishSuccess(page, 15*time.Second)
}
