package xiaohongshu

import (
	"bytes"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVideoCoverReadAndCopy(t *testing.T) {
	for _, suffix := range []string{".PnG", ".jpg", ".JPEG"} {
		t.Run(suffix, func(t *testing.T) {
			var fixture bytes.Buffer
			im := image.NewRGBA(image.Rect(0, 0, 2, 3))
			var err error
			if suffix == ".PnG" {
				err = png.Encode(&fixture, im)
			} else {
				err = jpeg.Encode(&fixture, im, nil)
			}
			if err != nil {
				t.Fatal(err)
			}
			tmp := t.TempDir()
			path := filepath.Join(tmp, "封面 1"+suffix)
			if err = os.WriteFile(path, fixture.Bytes(), 0600); err != nil {
				t.Fatal(err)
			}
			c, err := LoadVideoCover(&path)
			if err != nil || c == nil {
				t.Fatalf("rejected: %v", err)
			}
			scratch, remove, err := c.snapshot()
			if err != nil {
				t.Fatal(err)
			}
			defer remove()
			buf, err := os.ReadFile(scratch)
			if err != nil || !bytes.Equal(buf, fixture.Bytes()) || scratch == path {
				t.Fatal("local copy changed")
			}
			remove()
			if _, err = os.Stat(scratch); !os.IsNotExist(err) {
				t.Fatal("left unneeded temporary cover")
			}
			if err = os.WriteFile(path, fixture.Bytes()[:fixture.Len()/2], 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err = c.snapshot(); err == nil {
				t.Fatal("did not reject changed input")
			}
			if _, err = LoadVideoCover(&path); err == nil {
				t.Fatal("did not reject truncated file")
			}
		})
	}
}
func TestVideoCoverValidation(t *testing.T) {
	c, err := LoadVideoCover(nil)
	if c != nil || err != nil {
		t.Fatal("omission must not pick any implicit file")
	}
	tmp := t.TempDir()
	wrong := filepath.Join(tmp, "wrong.jpeg")
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wrong, data.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(tmp, "invalid.png")
	if err := os.WriteFile(bad, []byte("not an image"), 0600); err != nil {
		t.Fatal(err)
	}
	large := filepath.Join(tmp, "limit.png")
	f, err := os.Create(large)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.Truncate(maxCoverBytes + 1); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	for _, path := range []string{"", " ", "relative.png", "https://example.invalid/cover.png", "//server/no/cover.jpg", tmp, filepath.Join(tmp, "absent.png"), bad, wrong, large} {
		if c, err := LoadVideoCover(&path); c != nil || err == nil || strings.Contains(err.Error(), tmp) {
			t.Fatal("invalid file accepted or path leaked")
		}
	}
}
