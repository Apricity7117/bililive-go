// Package sidecar 提供视频与 ASS/XML 弹幕侧车文件的关联规则。
package sidecar

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/bililive-go/bililive-go/src/pkg/utils"
)

const (
	// VideoDirName 视频存储子目录名（位于 OutputTmpl 渲染结果去掉最终文件名后的原录播目录下）。
	VideoDirName = "videos"
	// DanmakuDirName 弹幕存储子目录名（与 videos/ 同级）。
	DanmakuDirName = "danmaku"
)

var videoExtensions = []string{".flv", ".mkv", ".ts", ".mp4"}

// IsVideo 判断路径是否为录制视频文件（兼容无扩展名及末尾纯数字编号的录制文件）。
func IsVideo(path string) bool {
	_, ok := utils.RecordingVideoBase(filepath.Base(path))
	return ok
}

// IsDanmaku 判断路径是否为 ASS/XML 弹幕侧车。
func IsDanmaku(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".ass", ".xml":
		return true
	default:
		return false
	}
}

// Base 返回去除录制扩展名后的文件基名，保留原始大小写及末尾纯数字编号。
func Base(path string) string {
	return utils.RecordingBase(filepath.Base(path))
}

// IsPartBase 判断 videoBase 是否为 rootBase 的录播姬三位序号分段。
func IsPartBase(videoBase, rootBase string) bool {
	if len(videoBase) != len(rootBase)+len("_PART000") {
		return false
	}
	if !strings.HasPrefix(videoBase, rootBase) {
		return false
	}
	rest := videoBase[len(rootBase):]
	if !strings.EqualFold(rest[:5], "_PART") {
		return false
	}
	for _, r := range rest[5:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// AssociatedBase 判断视频基名与侧车基名是否匹配（包括录播姬 PART 分段）。
func AssociatedBase(videoBase, sidecarBase string) bool {
	return videoBase == sidecarBase || IsPartBase(videoBase, sidecarBase)
}

// VideoPath 将模板渲染出的目标文件放入其原目录的 videos/ 子目录。
// 不依赖平台/主播层数，最终媒体路径的父目录基名固定为 videos。
func VideoPath(renderedPath string) string {
	return filepath.Join(filepath.Dir(renderedPath), VideoDirName, filepath.Base(renderedPath))
}

// DanmakuDir 返回视频对应的兄弟弹幕目录；视频不在新布局中时返回空字符串。
// 仅当输入路径的父目录基名为 videos 时才认为属于新布局，无法识别时返回空，
// 不回退到旧同目录侧车。
func DanmakuDir(videoPath string) string {
	dir := filepath.Dir(videoPath)
	if filepath.Base(dir) != VideoDirName {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), DanmakuDirName)
}

// VideoDir 返回弹幕对应的兄弟视频目录；弹幕不在新布局中时返回空字符串。
func VideoDir(danmakuPath string) string {
	dir := filepath.Dir(danmakuPath)
	if filepath.Base(dir) != DanmakuDirName {
		return ""
	}
	return filepath.Join(filepath.Dir(dir), VideoDirName)
}

// DanmakuPath 从新布局视频路径生成兄弟 danmaku/ 中的同基名路径。
// 视频不在新布局中或 ext 不是 .ass/.xml 时返回空字符串。
func DanmakuPath(videoPath, ext string) string {
	dir := DanmakuDir(videoPath)
	if dir == "" {
		return ""
	}
	ext = strings.ToLower(ext)
	if ext != ".ass" && ext != ".xml" {
		return ""
	}
	return filepath.Join(dir, Base(videoPath)+ext)
}

// ExactSidecarPaths 返回与视频精确同基名的 ASS/XML 路径（不含 PART 根侧车），
// 供烧录查找和重命名使用；视频不在新布局中时返回空结果。
func ExactSidecarPaths(videoPath string) []string {
	dir := DanmakuDir(videoPath)
	if dir == "" {
		return nil
	}
	base := Base(videoPath)
	return []string{filepath.Join(dir, base+".ass"), filepath.Join(dir, base+".xml")}
}

// PartRootBase 如果 videoBase 是录播姬 PART 分段基名（大小写不敏感），返回其根基名与 true。
func PartRootBase(videoBase string) (string, bool) {
	const suffixLen = len("_PART000")
	if len(videoBase) <= suffixLen {
		return "", false
	}
	root := videoBase[:len(videoBase)-suffixLen]
	if !IsPartBase(videoBase, root) {
		return "", false
	}
	return root, true
}

// SidecarPaths 返回视频对应的完整 ASS/XML 关联路径；PART 视频同时包含根基名侧车，
// 用于上传、展示和删除时避免把同一份弹幕复制成多个 PART 文件。
// 视频不在新布局中时返回空结果，不回退旧同目录侧车。
func SidecarPaths(videoPath string) []string {
	dir := DanmakuDir(videoPath)
	if dir == "" {
		return nil
	}
	base := Base(videoPath)
	bases := []string{base}
	if root, ok := PartRootBase(base); ok {
		bases = append(bases, root)
	}
	paths := make([]string, 0, len(bases)*2)
	for _, candidate := range bases {
		paths = append(paths, filepath.Join(dir, candidate+".ass"), filepath.Join(dir, candidate+".xml"))
	}
	return paths
}

// FindAssFile 返回视频精确同基名的 ASS 路径；不存在或视频不在新布局中时返回空字符串。
// 烧录阶段与批量烧录预检查共用此规则。
func FindAssFile(videoPath string) string {
	for _, p := range ExactSidecarPaths(videoPath) {
		if strings.EqualFold(filepath.Ext(p), ".ass") {
			if _, err := os.Stat(p); err == nil {
				return p
			}
		}
	}
	return ""
}

// HasVideoForBase 判断基名对应的视频或 PART 分段是否存在。
// dir 应为新布局 videos/ 目录，由调用方通过 DanmakuDir/VideoDir 定位。
func HasVideoForBase(dir, base string) bool {
	if IsVideo(base) {
		if fi, err := os.Stat(filepath.Join(dir, base)); err == nil && !fi.IsDir() {
			return true
		}
	}
	for _, ext := range videoExtensions {
		if fi, err := os.Stat(filepath.Join(dir, base+ext)); err == nil && !fi.IsDir() {
			return true
		}
	}
	listing, err := utils.ReadRecordingDirectory(dir)
	if err != nil {
		return false
	}
	target := listing.Key(base)
	for _, entry := range listing.Entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !IsVideo(name) {
			continue
		}
		videoBase := listing.Key(Base(name))
		if videoBase == target || IsPartBase(videoBase, target) {
			return true
		}
	}
	return false
}
