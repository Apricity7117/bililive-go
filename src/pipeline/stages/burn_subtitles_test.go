package stages

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bililive-go/bililive-go/src/pipeline"
	"github.com/stretchr/testify/require"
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
