package browser

import (
	"context"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"
	"github.com/go-rod/rod/lib/proto"
	"github.com/stretchr/testify/require"
)

func TestExternalPageLeavesBrowserAndOtherTabsOpen(t *testing.T) {
	binary := os.Getenv("XHS_TEST_CHROME")
	if binary == "" {
		t.Skip("set XHS_TEST_CHROME to a Chrome or Chromium executable")
	}

	local := launcher.New().Bin(binary).UserDataDir(t.TempDir()).Leakless(false).Headless(true)
	endpoint, err := local.Launch()
	require.NoError(t, err)
	t.Cleanup(local.Kill)

	owner := rod.New().ControlURL(endpoint)
	require.NoError(t, owner.Connect())
	t.Cleanup(func() { _ = owner.Close(); local.Cleanup() })
	other, err := owner.Page(proto.TargetCreateTarget{URL: "about:blank"})
	require.NoError(t, err)

	parsed, err := url.Parse(endpoint)
	require.NoError(t, err)
	setupCtx, cancelSetup := context.WithCancel(t.Context())
	defer cancelSetup()
	page, release, err := OpenExternalPage(setupCtx, "http://"+parsed.Host)
	cancelSetup()
	require.NoError(t, err)
	t.Cleanup(release)
	require.NotEqual(t, other.TargetID, page.TargetID)
	result, err := page.Eval("() => 42")
	require.NoError(t, err)
	require.Equal(t, 42, result.Value.Int())
	release()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pages, err := owner.Context(ctx).Pages()
	require.NoError(t, err)
	for _, remaining := range pages {
		require.NotEqual(t, page.TargetID, remaining.TargetID)
	}
	_, err = other.Context(ctx).Info()
	require.NoError(t, err)
}

func TestExternalPageRejectsInvalidEndpoint(t *testing.T) {
	_, _, err := OpenExternalPage(t.Context(), "file:///tmp/browser")
	require.Error(t, err)
}
