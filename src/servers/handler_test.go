package servers

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/mux"
	"github.com/stretchr/testify/assert"

	"github.com/bililive-go/bililive-go/src/configs"
)

func TestApplyOverridableDanmakuUpdatesPreservesInheritance(t *testing.T) {
	var override configs.OverridableConfig
	applyOverridableConfigUpdates(&override, map[string]interface{}{
		"danmaku": map[string]interface{}{
			"formats": []interface{}{"xml"},
		},
	})

	if assert.NotNil(t, override.Danmaku) {
		assert.Equal(t, []configs.DanmakuFormat{configs.DanmakuFormatXML}, override.Danmaku.Formats)
		assert.Zero(t, override.Danmaku.FontSize)
		assert.Nil(t, override.Danmaku.UseCookie)
	}
}

func TestGetSoopLiveAuthConfigDoesNotExposeSavedPassword(t *testing.T) {
	cfg := configs.NewConfig()
	cfg.SoopLiveAuth.Username = "tester"
	cfg.SoopLiveAuth.Password = "secret"
	configs.SetCurrentConfig(cfg)

	recorder := httptest.NewRecorder()
	getSoopLiveAuthConfig(recorder, nil)

	assert.Equal(t, 200, recorder.Code)

	var resp commonResp
	err := json.Unmarshal(recorder.Body.Bytes(), &resp)
	assert.NoError(t, err)

	data, ok := resp.Data.(map[string]any)
	assert.True(t, ok)
	assert.Equal(t, "tester", data["username"])
	assert.Equal(t, true, data["has_saved_credentials"])
	_, exists := data["password"]
	assert.False(t, exists)
}

func TestPutConfigWithoutFileReturnsWarning(t *testing.T) {
	previous := configs.GetCurrentConfig()
	t.Cleanup(func() {
		configs.SetCurrentConfig(previous)
	})
	configs.SetCurrentConfig(configs.NewConfig())

	recorder := httptest.NewRecorder()
	putConfig(recorder, nil)

	assert.Equal(t, 200, recorder.Code)
	var resp commonResp
	assert.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &resp))
	assert.Zero(t, resp.ErrNo)
	assert.Contains(t, resp.ErrMsg, "设置仅在内存中生效")
}

// TestPutConfigDoesNotWritePublishedIndexUnderRace 守护配置保存路径的并发约束：
// putConfig 只负责落盘，不得在可能被并发读取的已发布配置上重建索引
// （重建会对共享 liveRoomIndexCache 写入，触发并发 map 读写崩溃）。
// 本用例须在 -race 下运行。
func TestPutConfigDoesNotWritePublishedIndexUnderRace(t *testing.T) {
	const roomURL = "https://live.bilibili.com/123"

	previous := configs.GetCurrentConfig()
	t.Cleanup(func() {
		configs.SetCurrentConfig(previous)
	})

	cfg := configs.NewConfig()
	cfg.File = filepath.Join(t.TempDir(), "config.yml")
	// 故意不刷新索引：并发查找会一直走 miss 回退路径。
	cfg.LiveRooms = []configs.LiveRoom{{Url: roomURL, IsListening: true}}
	configs.SetCurrentConfig(cfg)
	published := configs.GetCurrentConfig()

	var wg sync.WaitGroup
	stop := make(chan struct{})

	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := published.GetLiveRoomByUrl(roomURL); err != nil {
					t.Errorf("查找已发布配置中的房间失败: %v", err)
					return
				}
				_, _ = published.GetLiveRoomByUrl("https://live.bilibili.com/404")
			}
		}()
	}

	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			putConfig(httptest.NewRecorder(), nil)
		}
	}()

	time.Sleep(200 * time.Millisecond)
	close(stop)
	wg.Wait()
}

func TestGetFileInfoAssociatesRootSidecarsWithPartVideo(t *testing.T) {
	tmpDir := t.TempDir()
	for _, name := range []string{"record_PART000.flv", "record.ass", "record.xml"} {
		assert.NoError(t, os.WriteFile(filepath.Join(tmpDir, name), []byte("data"), 0644))
	}
	cfg := configs.NewConfig()
	cfg.OutPutPath = tmpDir
	configs.SetCurrentConfig(cfg)

	// 旧同目录布局不再建立侧车关联。
	req := httptest.NewRequest("GET", "/api/file-info/", nil)
	req = mux.SetURLVars(req, map[string]string{"path": ""})
	resp := httptest.NewRecorder()
	getFileInfo(resp, req)

	assert.Equal(t, 200, resp.Code)
	var payload struct {
		Files []struct {
			Name         string   `json:"name"`
			SubtitleFile string   `json:"subtitle_file"`
			DanmakuFiles []string `json:"danmaku_files"`
		} `json:"files"`
	}
	assert.NoError(t, json.Unmarshal(resp.Body.Bytes(), &payload))
	// 旧同目录布局：videos/ 目录不存在（根目录浏览），ASS/XML 作为普通文件列出，
	// 视频条目不挂侧车关联。
	if assert.Len(t, payload.Files, 3) {
		for _, f := range payload.Files {
			if f.Name == "record_PART000.flv" {
				assert.Empty(t, f.SubtitleFile)
				assert.Empty(t, f.DanmakuFiles)
			}
		}
	}
}

func TestGetFileInfoAssociatesVideoLayoutSidecars(t *testing.T) {
	tmpDir := t.TempDir()
	roomDir := filepath.Join(tmpDir, "bili", "up")
	assert.NoError(t, os.MkdirAll(filepath.Join(roomDir, "videos"), 0755))
	assert.NoError(t, os.MkdirAll(filepath.Join(roomDir, "danmaku"), 0755))
	for _, name := range []string{"record.flv", "record_PART000.flv"} {
		assert.NoError(t, os.WriteFile(filepath.Join(roomDir, "videos", name), []byte("video"), 0644))
	}
	for _, name := range []string{"record.ass", "record.xml", "record_PART000.ass"} {
		assert.NoError(t, os.WriteFile(filepath.Join(roomDir, "danmaku", name), []byte("data"), 0644))
	}
	cfg := configs.NewConfig()
	cfg.OutPutPath = tmpDir
	configs.SetCurrentConfig(cfg)

	req := httptest.NewRequest("GET", "/api/file-info/", nil)
	req = mux.SetURLVars(req, map[string]string{"path": "bili/up/videos"})
	resp := httptest.NewRecorder()
	getFileInfo(resp, req)

	assert.Equal(t, 200, resp.Code)
	var payload struct {
		Files []struct {
			Name         string   `json:"name"`
			SubtitleFile string   `json:"subtitle_file"`
			DanmakuFiles []string `json:"danmaku_files"`
		} `json:"files"`
	}
	assert.NoError(t, json.Unmarshal(resp.Body.Bytes(), &payload))
	assert.Len(t, payload.Files, 2)

	byName := map[string]struct {
		SubtitleFile string
		DanmakuFiles []string
	}{}
	for _, f := range payload.Files {
		byName[f.Name] = struct {
			SubtitleFile string
			DanmakuFiles []string
		}{f.SubtitleFile, f.DanmakuFiles}
	}
	record := byName["record.flv"]
	assert.Equal(t, "bili/up/danmaku/record.ass", record.SubtitleFile)
	assert.ElementsMatch(t, []string{"bili/up/danmaku/record.ass", "bili/up/danmaku/record.xml"}, record.DanmakuFiles)

	part := byName["record_PART000.flv"]
	assert.Equal(t, "bili/up/danmaku/record_PART000.ass", part.SubtitleFile, "PART 视频自身基名侧车优先作为字幕")
	assert.ElementsMatch(t, []string{"bili/up/danmaku/record_PART000.ass", "bili/up/danmaku/record.ass", "bili/up/danmaku/record.xml"}, part.DanmakuFiles)
}

func TestRemoveDanmakuSidecarsIncludesPartRoot(t *testing.T) {
	tmpDir := t.TempDir()
	// 旧同目录布局：不删除任何文件（严格新布局边界）。
	partVideo := filepath.Join(tmpDir, "record_PART000.flv")
	for _, name := range []string{"record_PART000.ass", "record_PART000.xml", "record.ass", "record.xml"} {
		assert.NoError(t, os.WriteFile(filepath.Join(tmpDir, name), []byte("data"), 0644))
	}
	removeDanmakuSidecars(partVideo)
	for _, name := range []string{"record_PART000.ass", "record_PART000.xml", "record.ass", "record.xml"} {
		assert.FileExists(t, filepath.Join(tmpDir, name), "旧同目录布局文件不应被触碰")
	}

	// 新布局：删除完整关联侧车（含 PART 根基名）。
	root := t.TempDir()
	roomDir := filepath.Join(root, "room")
	assert.NoError(t, os.MkdirAll(filepath.Join(roomDir, "videos"), 0755))
	assert.NoError(t, os.MkdirAll(filepath.Join(roomDir, "danmaku"), 0755))
	for _, name := range []string{"record_PART000.ass", "record_PART000.xml", "record.ass", "record.xml"} {
		assert.NoError(t, os.WriteFile(filepath.Join(roomDir, "danmaku", name), []byte("data"), 0644))
	}
	partVideo = filepath.Join(roomDir, "videos", "record_PART000.flv")
	removeDanmakuSidecars(partVideo)
	for _, name := range []string{"record_PART000.ass", "record_PART000.xml", "record.ass", "record.xml"} {
		assert.NoFileExists(t, filepath.Join(roomDir, "danmaku", name))
	}
}

func TestSyncDanmakuSidecarsRenamesExactBaseOnly(t *testing.T) {
	root := t.TempDir()
	roomDir := filepath.Join(root, "room")
	assert.NoError(t, os.MkdirAll(filepath.Join(roomDir, "videos"), 0755))
	assert.NoError(t, os.MkdirAll(filepath.Join(roomDir, "danmaku"), 0755))
	// record_PART000.flv 与 record_PART001.flv 共享根基名 record 侧车。
	for _, name := range []string{"record_PART000.ass", "record.ass"} {
		assert.NoError(t, os.WriteFile(filepath.Join(roomDir, "danmaku", name), []byte("data"), 0644))
	}

	syncDanmakuSidecars(
		filepath.Join(roomDir, "videos", "record_PART000.flv"),
		filepath.Join(roomDir, "videos", "record_PART000_renamed.flv"),
	)
	assert.FileExists(t, filepath.Join(roomDir, "danmaku", "record_PART000_renamed.ass"), "精确同基名侧车应被重命名")
	assert.FileExists(t, filepath.Join(roomDir, "danmaku", "record.ass"), "共享根基名弹幕不应被重命名")
	if _, err := os.Stat(filepath.Join(roomDir, "danmaku", "record_PART000.ass")); err == nil {
		t.Fatal("旧精确侧车应已重命名")
	}
}
