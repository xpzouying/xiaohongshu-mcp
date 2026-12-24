package xiaohongshu

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const maxCoverBytes = 20 << 20

// VideoCover 只保存本地路径和内容摘要，不将路径或图片写入日志。
type VideoCover struct {
	path   string
	digest [sha256.Size]byte
}

func readCover(path string) ([]byte, error) {
	if !filepath.IsAbs(path) || strings.HasPrefix(filepath.ToSlash(path), "//") {
		return nil, errors.New("请传入本机封面图片的绝对路径")
	}
	if st, statErr := os.Stat(path); statErr != nil || !st.Mode().IsRegular() {
		return nil, errors.New("封面必须是本地普通文件")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("无法打开封面图片")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 {
		return nil, errors.New("封面必须是非空图片文件")
	}
	if info.Size() > maxCoverBytes {
		return nil, errors.New("封面超过本地 20 MiB 检查上限")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCoverBytes+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("读取封面失败或文件已变化")
	}
	return data, nil
}

// 先验证实际图片，避免已选视频后才发现图片损坏。
func LoadVideoCover(path *string) (*VideoCover, error) {
	if path == nil {
		return nil, nil
	}
	data, err := readCover(*path)
	if err != nil {
		return nil, err
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	ext := strings.ToLower(filepath.Ext(*path))
	if err != nil || !(format == "png" && ext == ".png" || format == "jpeg" && (ext == ".jpg" || ext == ".jpeg")) {
		return nil, errors.New("请使用图片内容与扩展名相符的 PNG 或 JPEG 文件")
	}
	if cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 36000000/cfg.Height {
		return nil, errors.New("封面尺寸超出本地解码范围（最多 3600 万像素）")
	}
	if _, _, err = image.Decode(bytes.NewReader(data)); err != nil {
		return nil, errors.New("封面图片不完整或已损坏")
	}
	return &VideoCover{path: *path, digest: sha256.Sum256(data)}, nil
}

// 只把已经校验的原图字节交给文件控件，避免同一路径被替换后提交了另一张图片。
func (c *VideoCover) snapshot() (string, func(), error) {
	data, err := readCover(c.path)
	if err != nil || sha256.Sum256(data) != c.digest {
		return "", nil, errors.New("封面在发布过程中已变化，已停止")
	}
	f, err := os.CreateTemp("", "xhs-cover-*"+strings.ToLower(filepath.Ext(c.path)))
	if err != nil {
		return "", nil, errors.New("无法准备本地封面副本")
	}
	cleanup := func() { _ = os.Remove(f.Name()) }
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		cleanup()
		return "", nil, errors.New("无法写入本地封面副本")
	}
	return f.Name(), cleanup, nil
}
