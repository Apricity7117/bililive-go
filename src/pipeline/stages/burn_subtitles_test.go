package stages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bililive-go/bililive-go/src/pipeline"
	"github.com/bililive-go/bililive-go/src/pkg/livelogger"
)

func TestBurnSubtitlesSkipsWhenOnlyXMLSidecarExists(t *testing.T) {
	dir := t.TempDir()
	videoPath := filepath.Join(dir, "record.flv")
	xmlPath := filepath.Join(dir, "record.xml")
	require.NoError(t, os.WriteFile(videoPath, []byte("video"), 0644))
	require.NoError(t, os.WriteFile(xmlPath, []byte("<i></i>"), 0644))

	stage, err := NewBurnSubtitlesStage(pipeline.StageConfig{})
	require.NoError(t, err)
	ctx := &pipeline.PipelineContext{Ctx: context.Background()}
	input := []pipeline.FileInfo{
		{Path: videoPath, Type: pipeline.FileTypeVideo},
		{Path: xmlPath, Type: pipeline.FileTypeOther},
	}

	output, err := stage.Execute(ctx, input)
	require.NoError(t, err)
	require.Equal(t, input, output)
	require.Contains(t, stage.(*BurnSubtitlesStage).GetLogs(), "跳过烧录")
}

func TestBurnSubtitlesFindsAssInSiblingDanmakuDir(t *testing.T) {
	root := t.TempDir()
	videoDir := filepath.Join(root, "videos")
	danmakuDir := filepath.Join(root, "danmaku")
	require.NoError(t, os.MkdirAll(videoDir, 0755))
	require.NoError(t, os.MkdirAll(danmakuDir, 0755))
	videoPath := filepath.Join(videoDir, "record.flv")
	assPath := filepath.Join(danmakuDir, "record.ass")
	require.NoError(t, os.WriteFile(videoPath, []byte("video"), 0644))
	require.NoError(t, os.WriteFile(assPath, []byte("[Script Info]"), 0644))

	stage, err := NewBurnSubtitlesStage(pipeline.StageConfig{})
	require.NoError(t, err)
	bs := stage.(*BurnSubtitlesStage)

	// 共享 helper 能从 videos/ 定位 danmaku/ 下精确同基名 ASS。
	if got := bs.findAssFile(videoPath); got != assPath {
		t.Fatalf("findAssFile = %q, want %q", got, assPath)
	}

	// XML-only：videos/ 下只有 record.xml 时不应找到 ASS。
	require.NoError(t, os.Remove(assPath))
	xmlPath := filepath.Join(danmakuDir, "record.xml")
	require.NoError(t, os.WriteFile(xmlPath, []byte("<i></i>"), 0644))
	if got := bs.findAssFile(videoPath); got != "" {
		t.Fatalf("XML-only 不应找到 ASS: %q", got)
	}

	// 旧同目录布局（视频旁的 .ass）不应被找到。
	legacyAss := filepath.Join(videoDir, "record.ass")
	require.NoError(t, os.WriteFile(legacyAss, []byte("[Script Info]"), 0644))
	if got := bs.findAssFile(videoPath); got != "" {
		t.Fatalf("旧同目录 ASS 不应被烧录查找命中: %q", got)
	}
}

func TestBurnSubtitlesUppercaseMKVDeleteSource(t *testing.T) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil && os.Getenv("BGO_REQUIRE_MEDIA_TESTS") != "1" {
		t.Skip("字幕烧录测试需要 FFmpeg")
	}
	require.NoError(t, err)
	if filters, filterErr := exec.CommandContext(t.Context(), ffmpeg, "-hide_banner", "-filters").CombinedOutput(); filterErr != nil || !strings.Contains(string(filters), " ass ") {
		if os.Getenv("BGO_REQUIRE_MEDIA_TESTS") != "1" {
			t.Skip("当前 FFmpeg 未编译 libass (ass 滤镜)，跳过真实烧录测试")
		}
	}
	root := t.TempDir()
	videoDir := filepath.Join(root, "videos")
	danmakuDir := filepath.Join(root, "danmaku")
	require.NoError(t, os.MkdirAll(videoDir, 0755))
	require.NoError(t, os.MkdirAll(danmakuDir, 0755))
	source := filepath.Join(videoDir, "clip.01.MKV")
	target := filepath.Join(videoDir, "clip.01.burned.mkv")
	run := func(args ...string) {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), ffmpeg, args...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
	run("-nostdin", "-v", "error", "-f", "lavfi", "-i", "color=size=160x120:rate=5:duration=1", "-c:v", "libx264", source)
	const ass = `[Script Info]
ScriptType: v4.00+
[V4+ Styles]
Format: Name, Fontname, Fontsize, PrimaryColour, Bold, Italic, Alignment
Style: Default,Arial,20,&H00FFFFFF,0,0,2
[Events]
Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text
Dialogue: 0,0:00:00.00,0:00:00.80,Default,,0,0,0,,字幕
`
	require.NoError(t, os.WriteFile(filepath.Join(danmakuDir, "clip.01.ass"), []byte(ass), 0o600))
	executor := pipeline.NewExecutor(nil)
	executor.RegisterStage(pipeline.StageNameBurnSubtitles, NewBurnSubtitlesStage)
	ctx := &pipeline.PipelineContext{Ctx: t.Context(), FFmpegPath: ffmpeg, Logger: livelogger.New(0, nil)}
	cfg := &pipeline.PipelineConfig{Stages: []pipeline.StageConfig{{
		Name:    pipeline.StageNameBurnSubtitles,
		Options: map[string]any{pipeline.OptionBurnDeleteSource: true},
	}}}
	_, err = executor.Execute(ctx, cfg, []pipeline.FileInfo{pipeline.NewVideoFileInfo(source)}, 0, nil, nil)
	require.NoError(t, err)
	require.NoFileExists(t, source)
	require.FileExists(t, target)
	run("-nostdin", "-v", "error", "-xerror", "-i", target, "-map", "0:v:0", "-abort_on", "empty_output", "-f", "null", "-")
}
