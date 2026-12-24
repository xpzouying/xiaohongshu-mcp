package xiaohongshu

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-rod/rod/lib/proto"
)

func TestVideoTargetScope(t *testing.T) {
	e := &proto.TargetTargetCrashed{TargetID: "A", ErrorCode: -36861}
	if videoEventError("B", e) != nil {
		t.Fatal("unrelated target")
	}
	var fault *rendererExit
	if !errors.As(videoEventError("A", e), &fault) || fault.code != 0xffff7003 {
		t.Fatal("missing renderer code")
	}
	if !errors.Is(videoEventError("A", &proto.TargetTargetDestroyed{TargetID: "A"}), errVideoClosed) {
		t.Fatal("closed target")
	}
}

func TestVideoDeadlineAndCancel(t *testing.T) {
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	start := time.Now()
	if !errors.Is(waitUnlessCancelled(ctx, time.Minute), context.DeadlineExceeded) || time.Since(start) > 500*time.Millisecond {
		t.Fatal("timeout ignored")
	}
	ctx2, stop2 := context.WithCancelCause(context.Background())
	stop2(errVideoClosed)
	if !errors.Is(waitUnlessCancelled(ctx2, time.Minute), errVideoClosed) {
		t.Fatal("cancel cause ignored")
	}
}

func TestVideoAttemptReportsUncertainSubmission(t *testing.T) {
	v := &videoAttempt{}
	ctx := context.WithValue(context.Background(), videoKey{}, v)
	for _, step := range []string{"wait_video", "title", "submitting", "confirm"} {
		videoPhase(ctx, step)
		failure := v.failure(errVideoClosed)
		attempted := step == "submitting" || step == "confirm"
		if !errors.Is(failure, errVideoClosed) || !strings.Contains(failure.Error(), step) || strings.Contains(failure.Error(), "请勿直接重发") != attempted || strings.Contains(failure.Error(), "未提交") == attempted {
			t.Fatal(failure)
		}
	}
}

func TestVideoRedirect(t *testing.T) {
	for _, s := range []string{"about:blank", "chrome-error://chromewebdata/", "https://creator.xiaohongshu.com/login", "https://creator.xiaohongshu.com/publish/publish?source=x", "https://example.invalid/done"} {
		if videoRedirectOK(s) {
			t.Fatal("false success")
		}
	}
	if !videoRedirectOK("https://creator.xiaohongshu.com/publish/success") {
		t.Fatal("success rejected")
	}
}
