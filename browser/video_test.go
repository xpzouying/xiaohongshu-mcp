package browser

import (
	"testing"

	hb "github.com/xpzouying/headless_browser"
)

func TestVideoOnlyOptions(t *testing.T) {
	for _, tt := range []struct {
		platform           string
		video, fingerprint bool
	}{
		{"windows", false, true}, {"windows", true, false}, {"windows", false, true}, {"linux", true, true}, {"darwin", true, true},
	} {
		c := &browserConfig{}
		WithFingerprintSeed(12345)(c)
		if tt.video {
			WithVideoUpload()(c)
		}
		out := &hb.Config{}
		for _, opt := range launchOptions(true, c, tt.platform) {
			opt(out)
		}
		if out.Fingerprint != tt.fingerprint || out.StealthJS || !out.Headless {
			t.Fatal("unexpected options")
		}
		if !tt.fingerprint && (out.FingerprintSeed != 0 || out.ExtraFlags["fingerprint-brand"] != "") {
			t.Fatal("video has fingerprint parameters")
		}
		if tt.fingerprint && (out.FingerprintSeed != 12345 || out.ExtraFlags["fingerprint-brand"] != "Chrome") {
			t.Fatal("non-video configuration changed")
		}
	}
}
