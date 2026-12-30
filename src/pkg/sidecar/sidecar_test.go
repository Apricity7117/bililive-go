package sidecar

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSidecarPartAssociation(t *testing.T) {
	if !AssociatedBase("record_PART000", "record") {
		t.Fatal("PART 视频应关联根侧车")
	}
	if AssociatedBase("record_PART00A", "record") {
		t.Fatal("非数字 PART 后缀不应匹配")
	}
	paths := SidecarPaths(filepath.Join("/tmp", "record_PART000.flv"))
	if len(paths) != 0 {
		t.Fatalf("非新布局路径不应返回侧车: %#v", paths)
	}
	video := filepath.Join("/tmp", "room", VideoDirName, "record_PART000.flv")
	paths = SidecarPaths(video)
	if len(paths) != 4 || paths[2] != filepath.Join("/tmp", "room", DanmakuDirName, "record.ass") {
		t.Fatalf("PART 侧车路径错误: %#v", paths)
	}
}

func TestHasVideoForBaseIncludesPart(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "record_PART000.flv"), []byte("video"), 0644); err != nil {
		t.Fatal(err)
	}
	if !HasVideoForBase(dir, "record") {
		t.Fatal("应识别 PART 视频")
	}
	if !HasVideoForBase(dir, "record_PART000") {
		t.Fatal("应识别精确同名视频")
	}
}

func TestVideoPathInsertsVideosSegment(t *testing.T) {
	paths := map[string]string{
		"/out/bili/up/2026-01-01_rec.flv":        "/out/bili/up/videos/2026-01-01_rec.flv",
		"/out/bili/up/s1/s2/rec.mp4":             "/out/bili/up/s1/s2/videos/rec.mp4",
		"/out/rec.flv":                           "/out/videos/rec.flv",
		filepath.Join("/out", "videos", "x.flv"): filepath.Join("/out", "videos", "videos", "x.flv"),
	}
	for input, want := range paths {
		if got := VideoPath(input); got != want {
			t.Fatalf("VideoPath(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDanmakuDirVideoDirRoundTrip(t *testing.T) {
	video := filepath.Join("/out", "bili", "up", VideoDirName, "rec.flv")
	dmDir := DanmakuDir(video)
	if dmDir != filepath.Join("/out", "bili", "up", DanmakuDirName) {
		t.Fatalf("DanmakuDir = %q", dmDir)
	}
	if got := VideoDir(filepath.Join(dmDir, "rec.ass")); got != filepath.Dir(video) {
		t.Fatalf("VideoDir = %q", got)
	}
	// 非新布局输入不返回结果
	if DanmakuDir(filepath.Join("/out", "bili", "up", "rec.flv")) != "" {
		t.Fatal("非 videos/ 目录的视频不应给出弹幕目录")
	}
	if VideoDir(filepath.Join("/out", "bili", "up", "rec.ass")) != "" {
		t.Fatal("非 danmaku/ 目录的弹幕不应给出视频目录")
	}
	// 嵌套 videos 目录（自定义目录名撞名）也应能识别父级兄弟结构
	nested := filepath.Join("/out", "videos", "up", VideoDirName, "rec.ts")
	if got := DanmakuDir(nested); got != filepath.Join("/out", "videos", "up", DanmakuDirName) {
		t.Fatalf("嵌套目录 DanmakuDir = %q", got)
	}
}

func TestDanmakuPathAndExactSidecars(t *testing.T) {
	video := filepath.Join("/out", "room", VideoDirName, "rec.flv")
	if got := DanmakuPath(video, ".ass"); got != filepath.Join("/out", "room", DanmakuDirName, "rec.ass") {
		t.Fatalf("DanmakuPath = %q", got)
	}
	if got := DanmakuPath(video, ".xml"); got != filepath.Join("/out", "room", DanmakuDirName, "rec.xml") {
		t.Fatalf("DanmakuPath = %q", got)
	}
	if DanmakuPath(video, ".srt") != "" {
		t.Fatal("仅允许 .ass/.xml 扩展名")
	}
	if DanmakuPath(filepath.Join("/out", "room", "rec.flv"), ".ass") != "" {
		t.Fatal("非新布局视频不应生成弹幕路径")
	}
	exact := ExactSidecarPaths(video)
	want := []string{
		filepath.Join("/out", "room", DanmakuDirName, "rec.ass"),
		filepath.Join("/out", "room", DanmakuDirName, "rec.xml"),
	}
	if len(exact) != 2 || exact[0] != want[0] || exact[1] != want[1] {
		t.Fatalf("ExactSidecarPaths = %#v", exact)
	}
	if ExactSidecarPaths(filepath.Join("/out", "room", "rec.flv")) != nil {
		t.Fatal("非新布局视频不应返回精确侧车")
	}
}

func TestFindAssFile(t *testing.T) {
	video := filepath.Join(t.TempDir(), "room", VideoDirName, "rec.flv")
	// 视频目录尚未创建，无 ASS 可查
	if FindAssFile(video) != "" {
		t.Fatal("无 ASS 时应返回空")
	}
	if err := os.MkdirAll(filepath.Join(t.TempDir(), "room", DanmakuDirName), 0755); err != nil {
		t.Fatal(err)
	}
	// 使用真实磁盘验证
	root := t.TempDir()
	dmDir := filepath.Join(root, "room", DanmakuDirName)
	if err := os.MkdirAll(dmDir, 0755); err != nil {
		t.Fatal(err)
	}
	v := filepath.Join(root, "room", VideoDirName, "rec.flv")
	if FindAssFile(v) != "" {
		t.Fatal("danmaku 目录为空时应返回空")
	}
	if err := os.WriteFile(filepath.Join(dmDir, "rec.ass"), []byte("ass"), 0644); err != nil {
		t.Fatal(err)
	}
	if got := FindAssFile(v); got != filepath.Join(dmDir, "rec.ass") {
		t.Fatalf("FindAssFile = %q", got)
	}
	// PART 视频不匹配根基名 ASS（精确同基名语义）
	if FindAssFile(filepath.Join(root, "room", VideoDirName, "rec_PART000.flv")) != "" {
		t.Fatal("PART 视频不应匹配根基名 ASS")
	}
}

func TestSidecarPartCaseAndVideoDirCaseInsensitive(t *testing.T) {
	// 小写 _part000 与 IsPartBase 语义一致
	lowerPart := filepath.Join("/out", "room", VideoDirName, "rec_part000.flv")
	paths := SidecarPaths(lowerPart)
	if len(paths) != 4 || paths[2] != filepath.Join("/out", "room", DanmakuDirName, "rec.ass") {
		t.Fatalf("SidecarPaths(%q) = %#v", lowerPart, paths)
	}

	// videos/ 目录中无 .ass 时仍能准确识别文件系统大小写敏感性，避免误判 PART 弹幕孤立
	videoDir := filepath.Join(t.TempDir(), VideoDirName)
	if err := os.MkdirAll(videoDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(videoDir, "RECORD_PART000.flv"), []byte("flv"), 0644); err != nil {
		t.Fatal(err)
	}
	_, lowerErr := os.Stat(filepath.Join(videoDir, "record_part000.flv"))
	ignoreCase := lowerErr == nil
	got := HasVideoForBase(videoDir, "record")
	if got != ignoreCase {
		t.Fatalf("HasVideoForBase(videoDir, \"record\") = %v, want %v (ignoreCase=%v)", got, ignoreCase, ignoreCase)
	}
}
