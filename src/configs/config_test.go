package configs

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/bililive-go/bililive-go/src/pkg/ratelimit"
	"github.com/bililive-go/bililive-go/src/types"
	"github.com/stretchr/testify/assert"
	"gopkg.in/yaml.v3"
)

func TestNewConfig(t *testing.T) {
	file := "../../config.yml"
	c, err := NewConfigWithFile("../../config.yml")
	assert.NoError(t, err)
	assert.Equal(t, file, c.File)
}

func TestRPC_Verify(t *testing.T) {
	var rpc *RPC
	assert.NoError(t, rpc.verify())
	rpc = new(RPC)
	rpc.Bind = "foo@bar"
	assert.NoError(t, rpc.verify())
	rpc.Enable = true
	assert.Error(t, rpc.verify())
}

func TestConfig_Verify(t *testing.T) {
	var cfg *Config
	assert.Error(t, cfg.Verify())
	cfg = &Config{
		RPC:        defaultRPC,
		Interval:   30,
		OutPutPath: os.TempDir(),
		Danmaku:    defaultDanmakuConfig,
	}
	assert.NoError(t, cfg.Verify())
	cfg.Interval = 0
	assert.Error(t, cfg.Verify())
	cfg.Interval = 30
	cfg.OutPutPath = "foobar"
	assert.Error(t, cfg.Verify())
	cfg.OutPutPath = os.TempDir()
	cfg.RPC.Enable = false
	assert.Error(t, cfg.Verify())
}

func TestDefaultUpdateConfig(t *testing.T) {
	cfg := NewConfig()
	assert.False(t, cfg.Update.AutoCheck)
	assert.Equal(t, 6, cfg.Update.CheckIntervalHours)
	assert.False(t, cfg.Update.AutoDownload)
	assert.False(t, cfg.Update.IncludePrerelease)

	configured, err := NewConfigWithBytes([]byte(`
update:
  auto_check: true
  auto_download: true
`))
	assert.NoError(t, err)
	assert.True(t, configured.Update.AutoCheck)
	assert.True(t, configured.Update.AutoDownload)
}

func TestResolveConfigForRoom(t *testing.T) {
	cfg := &Config{
		Interval:   60,
		OutPutPath: "/global",
		FfmpegPath: "/usr/bin/ffmpeg",
		PlatformConfigs: map[string]PlatformConfig{
			"douyin": {
				OverridableConfig: OverridableConfig{
					Interval:   intPtr(30),
					OutPutPath: stringPtr("/douyin"),
				},
			},
		},
	}

	room := &LiveRoom{
		Url: "https://live.douyin.com/123456",
		OverridableConfig: OverridableConfig{
			Interval: intPtr(15),
		},
	}

	resolved := cfg.ResolveConfigForRoom(room, "douyin")

	// Room-level override should take precedence
	assert.Equal(t, 15, resolved.Interval)
	// Platform-level override should take precedence over global
	assert.Equal(t, "/douyin", resolved.OutPutPath)
	// Global value should be used when no override exists
	assert.Equal(t, "/usr/bin/ffmpeg", resolved.FfmpegPath)
}

func TestGetPlatformMinAccessInterval(t *testing.T) {
	cfg := &Config{
		PlatformConfigs: map[string]PlatformConfig{
			"douyin": {
				OverridableConfig:    OverridableConfig{},
				MinAccessIntervalSec: 5,
			},
		},
	}

	// Test existing platform
	interval := cfg.GetPlatformMinAccessInterval("douyin")
	assert.Equal(t, 5, interval)

	// Test non-existing platform - returns default minimum interval of 1 second
	interval = cfg.GetPlatformMinAccessInterval("bilibili")
	assert.Equal(t, 1, interval) // 默认最小间隔为 1 秒，防止无限制高频访问
}

func TestPlatformRateLimitRemainsDisabledAfterConfigUpdate(t *testing.T) {
	const roomURL = "https://live.douyin.com/123456"
	limiter := ratelimit.GetGlobalRateLimiter()
	t.Cleanup(func() {
		SetCurrentConfig(NewConfig())
	})

	cfg := NewConfig()
	cfg.LiveRooms = []LiveRoom{{Url: roomURL, IsListening: true}}
	cfg.RefreshLiveRoomIndexCache()
	SetCurrentConfig(cfg)

	if limits := limiter.GetAllPlatformLimits(); len(limits) != 0 {
		t.Fatalf("配置加载后平台限流应保持关闭，实际限制：%v", limits)
	}

	if _, err := SetLiveRoomId(roomURL, types.LiveID("douyin-test")); err != nil {
		t.Fatalf("写入临时 LiveId 失败: %v", err)
	}
	if limits := limiter.GetAllPlatformLimits(); len(limits) != 0 {
		t.Fatalf("临时配置更新后平台限流应保持关闭，实际限制：%v", limits)
	}
}

// TestGetLiveRoomByUrlConcurrent 保证在共享的不可变配置快照上并发查询房间时不会
// 触发 Go 运行时的 "concurrent map read and map write" fatal error。
// 回归此前的 bug：GetLiveRoomByUrl 在缓存未命中时会调用 RefreshLiveRoomIndexCache
// 写入共享快照的 map，与其它 goroutine 的读并发时导致崩溃。
// 使用 -race 运行可进一步检测数据竞争。
func TestGetLiveRoomByUrlConcurrent(t *testing.T) {
	cfg := NewConfig()
	cfg.LiveRooms = []LiveRoom{
		{Url: "https://live.bilibili.com/1", IsListening: true},
		{Url: "https://live.bilibili.com/2", IsListening: true},
	}
	cfg.RefreshLiveRoomIndexCache()

	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 500; j++ {
				// 交替命中缓存与未命中（触发原先的写-回退路径）。
				if (i+j)%2 == 0 {
					room, err := cfg.GetLiveRoomByUrl("https://live.bilibili.com/1")
					assert.NoError(t, err)
					assert.Equal(t, "https://live.bilibili.com/1", room.Url)
				} else {
					_, err := cfg.GetLiveRoomByUrl("https://live.bilibili.com/does-not-exist")
					assert.Error(t, err)
				}
			}
		}(i)
	}
	wg.Wait()
}

func TestBackwardsCompatibility(t *testing.T) {
	// Test that old config files still work
	oldConfigYaml := `
rpc:
  enable: true
  bind: :8080
debug: false
interval: 30
out_put_path: ./
live_rooms:
- url: https://live.bilibili.com/123456
  is_listening: true
`
	cfg, err := NewConfigWithBytes([]byte(oldConfigYaml))
	assert.NoError(t, err)
	assert.NotNil(t, cfg.PlatformConfigs)
	assert.Equal(t, 30, cfg.Interval)
	assert.Len(t, cfg.LiveRooms, 1)
	assert.Equal(t, "https://live.bilibili.com/123456", cfg.LiveRooms[0].Url)

	// Test that resolve works with no overrides
	resolved := cfg.ResolveConfigForRoom(&cfg.LiveRooms[0], "bilibili")
	assert.Equal(t, 30, resolved.Interval)
	assert.Equal(t, "./", resolved.OutPutPath)
}

func TestDanmakuFormatsMigrationAndValidation(t *testing.T) {
	withoutFormats, err := NewConfigWithBytes([]byte(`
danmaku:
  font_size: 40
`))
	assert.NoError(t, err)
	assert.Equal(t, []DanmakuFormat{DanmakuFormatASS}, withoutFormats.Danmaku.Formats)

	legacy, err := NewConfigWithBytes([]byte(`
danmaku:
  enable: true
  save_gift: false
`))
	assert.NoError(t, err)
	assert.True(t, legacy.DanmakuEnable)
	assert.Equal(t, []DanmakuFormat{DanmakuFormatXML}, legacy.Danmaku.Formats)
	assert.False(t, *legacy.Danmaku.RecordGift)
	assert.False(t, *legacy.Danmaku.RecordHuyaGift)

	legacyTimestampOnly, err := NewConfigWithBytes([]byte(`
danmaku:
  use_server_timestamp: false
`))
	assert.NoError(t, err)
	assert.Equal(t, []DanmakuFormat{DanmakuFormatXML}, legacyTimestampOnly.Danmaku.Formats)
	assert.False(t, legacyTimestampOnly.Danmaku.ServerTimestampEnabled())

	jsonOnly, err := NewConfigWithBytes([]byte(`
danmaku:
  formats: [json]
`))
	assert.Error(t, err)
	assert.Nil(t, jsonOnly)

	empty, err := NewConfigWithBytes([]byte(`
danmaku:
  formats: []
`))
	assert.ErrorContains(t, err, "至少选择一种")
	assert.Nil(t, empty)

	unknown, err := NewConfigWithBytes([]byte(`
danmaku:
  formats: [yaml]
`))
	assert.ErrorContains(t, err, "不支持的格式")
	assert.Nil(t, unknown)

	jsonWithUnknown, err := NewConfigWithBytes([]byte(`
danmaku:
  formats: [xml, json, yaml]
`))
	assert.ErrorContains(t, err, "不支持的格式")
	assert.Nil(t, jsonWithUnknown)
}

func TestDanmakuConfigInheritance(t *testing.T) {
	global := GetDefaultDanmakuConfig()
	global.Formats = []DanmakuFormat{DanmakuFormatASS}
	platformFormats := []DanmakuFormat{DanmakuFormatXML}
	platformCookie := false
	platformFontSize := 48
	room := &LiveRoom{Url: "https://live.bilibili.com/123"}
	room.Danmaku = &DanmakuConfig{Formats: []DanmakuFormat{DanmakuFormatASS}}
	cfg := &Config{
		Danmaku: global,
		PlatformConfigs: map[string]PlatformConfig{
			"bilibili": {OverridableConfig: OverridableConfig{Danmaku: &DanmakuConfig{
				Formats: platformFormats, UseCookie: &platformCookie, FontSize: platformFontSize,
			}}},
		},
	}

	resolved := cfg.ResolveConfigForRoom(room, "bilibili")
	assert.Equal(t, []DanmakuFormat{DanmakuFormatASS}, resolved.Danmaku.Formats)
	assert.Equal(t, platformFontSize, resolved.Danmaku.FontSize)
	assert.NotNil(t, resolved.Danmaku.UseCookie)
	assert.False(t, *resolved.Danmaku.UseCookie)

	room.Danmaku = &DanmakuConfig{}
	resolved = cfg.ResolveConfigForRoom(room, "bilibili")
	assert.Equal(t, platformFormats, resolved.Danmaku.Formats)
}

func TestLiveRoomPinnedConfigCompatibility(t *testing.T) {
	configYAML := `
rpc:
  enable: true
  bind: :8080
interval: 30
out_put_path: ./
live_rooms:
- url: https://live.bilibili.com/100
  is_listening: true
  pinned: true
- url: https://live.bilibili.com/200
  is_listening: true
`

	cfg, err := NewConfigWithBytes([]byte(configYAML))
	assert.NoError(t, err)
	assert.True(t, cfg.LiveRooms[0].Pinned)
	assert.False(t, cfg.LiveRooms[1].Pinned)

	encoded, err := yaml.Marshal(cfg.LiveRooms)
	assert.NoError(t, err)
	assert.Contains(t, string(encoded), "pinned: true")
	assert.NotContains(t, string(encoded), "pinned: false")
}

func TestGetPlatformKeyFromUrl(t *testing.T) {
	tests := []struct {
		url      string
		expected string
	}{
		{"https://live.bilibili.com/123456", "bilibili"},
		{"https://live.douyin.com/789", "douyin"},
		{"https://v.douyin.com/abc", "douyin"},
		{"https://www.douyu.com/room/123", "douyu"},
		{"https://play.sooplive.com/mbntv", "sooplive"},
		{"https://cdn.example.com/live/stream.m3u8", PlatformKeyM3U8},
		{"https://cdn.example.com/live/stream.M3U8?token=abc", PlatformKeyM3U8},
		{"https://live.bilibili.com/123456.m3u8", "bilibili"},
		{"https://unknown.domain.com/room", "unknown.domain.com"},
		{"invalid-url", ""},
	}

	for _, test := range tests {
		result := GetPlatformKeyFromUrl(test.url)
		assert.Equal(t, test.expected, result, "URL: %s", test.url)
	}
}

func TestSetCookieDeletesEmptyCookie(t *testing.T) {
	cfg := NewConfig()
	cfg.Cookies = map[string]string{
		"play.sooplive.com": "SESS=abc",
	}
	SetCurrentConfig(cfg)

	newCfg, err := SetCookie("play.sooplive.com", "")
	assert.NoError(t, err)
	assert.NotNil(t, newCfg)
	_, exists := newCfg.Cookies["play.sooplive.com"]
	assert.False(t, exists)
}

func TestNormalizeLiveRoomUrl(t *testing.T) {
	assert.Equal(t, "https://www.douyu.com/123", NormalizeLiveRoomUrl("https://m.douyu.com/123"))
	// 非别名域名原样返回
	assert.Equal(t, "https://live.douyin.com/456", NormalizeLiveRoomUrl("https://live.douyin.com/456"))
	assert.Equal(t, "not a url", NormalizeLiveRoomUrl("not a url"))
	// 抖音首页 query 形态 → 规范长链
	assert.Equal(t, "https://live.douyin.com/670024121496",
		NormalizeLiveRoomUrl("https://live.douyin.com/?live_web_rid=670024121496"))
	assert.Equal(t, "https://live.douyin.com/670024121496",
		NormalizeLiveRoomUrl("https://live.douyin.com/?activity_name=x&anchor_id=123&live_web_rid=670024121496&z=1"))
	assert.Equal(t, "https://live.douyin.com/670024121496",
		NormalizeLiveRoomUrl("https://live.douyin.com?live_web_rid=670024121496"))
	// 已有 path 房间号时不覆盖 query
	assert.Equal(t, "https://live.douyin.com/456?live_web_rid=789",
		NormalizeLiveRoomUrl("https://live.douyin.com/456?live_web_rid=789"))
	// 无 live_web_rid / 非数字值 / 只认 live_web_rid 不认 room_id，均原样返回
	assert.Equal(t, "https://live.douyin.com/?room_id=7688588152885267238",
		NormalizeLiveRoomUrl("https://live.douyin.com/?room_id=7688588152885267238"))
	assert.Equal(t, "https://live.douyin.com/?live_web_rid=abc123",
		NormalizeLiveRoomUrl("https://live.douyin.com/?live_web_rid=abc123"))
	assert.Equal(t, "https://live.douyin.com/?live_web_rid=",
		NormalizeLiveRoomUrl("https://live.douyin.com/?live_web_rid="))
	assert.Equal(t, "https://live.douyin.com/", NormalizeLiveRoomUrl("https://live.douyin.com/"))
}

// 手动编辑配置写入 m.douyu.com 房间时，加载阶段应规范化为 www.douyu.com
func TestNewConfigPostProcessNormalizesAliasRoom(t *testing.T) {
	cfg := &Config{LiveRooms: []LiveRoom{
		{Url: "https://m.douyu.com/9999"},
		{Url: "https://live.douyin.com/1111"},
	}}
	newConfigPostProcess(cfg)
	assert.Equal(t, "https://www.douyu.com/9999", cfg.LiveRooms[0].Url)
	assert.Equal(t, "https://live.douyin.com/1111", cfg.LiveRooms[1].Url)
}

// 规范化后撞成同一 URL 的存量条目（升级前保存的坏形态 + 正常长链）必须去重，避免双录
func TestNewConfigPostProcessDedupesNormalizedRooms(t *testing.T) {
	// 抖音：query 形态与长链并存 → 合并为一条
	cfg := &Config{LiveRooms: []LiveRoom{
		{Url: "https://live.douyin.com/?live_web_rid=670024121496", IsListening: true},
		{Url: "https://live.douyin.com/670024121496", IsListening: true},
		{Url: "https://live.douyin.com/73832228797", IsListening: true},
	}}
	newConfigPostProcess(cfg)
	assert.Len(t, cfg.LiveRooms, 2)
	assert.Equal(t, "https://live.douyin.com/670024121496", cfg.LiveRooms[0].Url)
	assert.True(t, cfg.LiveRooms[0].IsListening)
	assert.Equal(t, "https://live.douyin.com/73832228797", cfg.LiveRooms[1].Url)

	// 斗鱼：别名形态与标准形态并存 → 合并为一条
	cfg = &Config{LiveRooms: []LiveRoom{
		{Url: "https://m.douyu.com/123"},
		{Url: "https://www.douyu.com/123", IsListening: true},
	}}
	newConfigPostProcess(cfg)
	assert.Len(t, cfg.LiveRooms, 1)
	assert.Equal(t, "https://www.douyu.com/123", cfg.LiveRooms[0].Url)
	// is_listening 任一为真即为真（先线条目 false，被后线 true 救回）
	assert.True(t, cfg.LiveRooms[0].IsListening)

	// notify_only 全部为真才为真：录制定单不被 notify_only 副本拖累
	cfg = &Config{LiveRooms: []LiveRoom{
		{Url: "https://live.douyin.com/111", IsListening: true},
		{Url: "https://live.douyin.com/?live_web_rid=111", NotifyOnly: true},
	}}
	newConfigPostProcess(cfg)
	assert.Len(t, cfg.LiveRooms, 1)
	assert.False(t, cfg.LiveRooms[0].NotifyOnly)
	assert.True(t, cfg.LiveRooms[0].IsListening)

	// 两条都是 notify_only 时保持仅提醒
	cfg = &Config{LiveRooms: []LiveRoom{
		{Url: "https://live.douyin.com/222", NotifyOnly: true, IsListening: true},
		{Url: "https://live.douyin.com/?live_web_rid=222", NotifyOnly: true, IsListening: true},
	}}
	newConfigPostProcess(cfg)
	assert.Len(t, cfg.LiveRooms, 1)
	assert.True(t, cfg.LiveRooms[0].NotifyOnly)

	// pinned 任一为真时保留置顶状态，避免去重合并丢失置顶
	cfg = &Config{LiveRooms: []LiveRoom{
		{Url: "https://m.douyu.com/456", IsListening: true},
		{Url: "https://www.douyu.com/456", IsListening: true, Pinned: true},
	}}
	newConfigPostProcess(cfg)
	assert.Len(t, cfg.LiveRooms, 1)
	assert.Equal(t, "https://www.douyu.com/456", cfg.LiveRooms[0].Url)
	assert.True(t, cfg.LiveRooms[0].Pinned)
}

func TestHierarchicalConfigFromExistingConfig(t *testing.T) {
	// 使用内联配置字符串测试层级配置功能，不依赖外部 config.yml 文件
	hierarchicalConfigYaml := `
rpc:
  enable: true
  bind: :8080
debug: false
interval: 20
out_put_path: ./
live_rooms:
- url: https://live.bilibili.com/123456
  is_listening: true
platform_configs:
  bilibili:
    interval: 30
    name: "哔哩哔哩"
    min_access_interval_sec: 1
  douyin:
    interval: 15
    name: "抖音"
`
	cfg, err := NewConfigWithBytes([]byte(hierarchicalConfigYaml))
	assert.NoError(t, err)
	assert.NotNil(t, cfg.PlatformConfigs)
	assert.Equal(t, 20, cfg.Interval) // 全局配置
	assert.Equal(t, "./", cfg.OutPutPath)

	// 验证平台配置已正确加载
	assert.Len(t, cfg.PlatformConfigs, 2)
	assert.Equal(t, 30, *cfg.PlatformConfigs["bilibili"].Interval)
	assert.Equal(t, 15, *cfg.PlatformConfigs["douyin"].Interval)

	// 测试 bilibili 平台使用平台级覆盖配置
	room := &LiveRoom{Url: "https://live.bilibili.com/123456"}
	resolved := cfg.ResolveConfigForRoom(room, "bilibili")
	assert.Equal(t, 30, resolved.Interval)     // 平台级覆盖 (bilibili 有 interval: 30)
	assert.Equal(t, "./", resolved.OutPutPath) // 使用全局设置 (无覆盖)

	// 测试 douyin 平台使用平台级覆盖配置
	roomDouyin := &LiveRoom{Url: "https://live.douyin.com/789"}
	resolvedDouyin := cfg.ResolveConfigForRoom(roomDouyin, "douyin")
	assert.Equal(t, 15, resolvedDouyin.Interval) // 平台级覆盖 (douyin 有 interval: 15)

	// 测试没有平台配置时使用全局默认值
	roomUnknown := &LiveRoom{Url: "https://unknown.platform.com/123"}
	resolvedUnknown := cfg.ResolveConfigForRoom(roomUnknown, "unknown")
	assert.Equal(t, 20, resolvedUnknown.Interval) // 使用全局默认值
}

func TestBarkConfig_Load(t *testing.T) {
	barkConfigYaml := `
rpc:
  enable: true
  bind: :8080
interval: 20
out_put_path: ./
notify:
  bark:
    enable: true
    serverURL: "https://my-bark.example.com"
    deviceKey: "test_device_key_123456"
    sound: "alarm"
    group: "bililive-go"
    icon: "https://example.com/icon.png"
    level: "timeSensitive"
`
	cfg, err := NewConfigWithBytes([]byte(barkConfigYaml))
	assert.NoError(t, err)
	assert.True(t, cfg.Notify.Bark.Enable)
	assert.Equal(t, "https://my-bark.example.com", cfg.Notify.Bark.ServerURL)
	assert.Equal(t, "test_device_key_123456", cfg.Notify.Bark.DeviceKey)
	assert.Equal(t, "alarm", cfg.Notify.Bark.Sound)
	assert.Equal(t, "bililive-go", cfg.Notify.Bark.Group)
	assert.Equal(t, "https://example.com/icon.png", cfg.Notify.Bark.Icon)
	assert.Equal(t, "timeSensitive", cfg.Notify.Bark.Level)
}

func TestBarkConfig_BackwardCompatibility(t *testing.T) {
	// 旧配置文件没有 bark 字段，应正常加载且使用默认值
	oldConfigYaml := `
rpc:
  enable: true
  bind: :8080
interval: 30
out_put_path: ./
notify:
  telegram:
    enable: false
  email:
    enable: false
`
	cfg, err := NewConfigWithBytes([]byte(oldConfigYaml))
	assert.NoError(t, err)
	assert.False(t, cfg.Notify.Bark.Enable)
	assert.Equal(t, "https://api.day.app", cfg.Notify.Bark.ServerURL)
	assert.Equal(t, "bililive-go", cfg.Notify.Bark.Group)
}

func TestBarkConfig_DefaultValues(t *testing.T) {
	cfg := NewConfig()
	assert.False(t, cfg.Notify.Bark.Enable)
	assert.Equal(t, "https://api.day.app", cfg.Notify.Bark.ServerURL)
	assert.Equal(t, "bililive-go", cfg.Notify.Bark.Group)
	assert.Equal(t, "", cfg.Notify.Bark.DeviceKey)
	assert.Equal(t, "", cfg.Notify.Bark.Sound)
	assert.Equal(t, "", cfg.Notify.Bark.Icon)
	assert.Equal(t, "", cfg.Notify.Bark.Level)
}

func TestGotifyConfig_Load(t *testing.T) {
	gotifyConfigYaml := `
rpc:
  enable: true
  bind: :8080
interval: 20
out_put_path: ./
notify:
  gotify:
    enable: true
    serverURL: "https://gotify.example.com"
    token: "test_gotify_token"
    priority: 8
`
	cfg, err := NewConfigWithBytes([]byte(gotifyConfigYaml))
	assert.NoError(t, err)
	assert.True(t, cfg.Notify.Gotify.Enable)
	assert.Equal(t, "https://gotify.example.com", cfg.Notify.Gotify.ServerURL)
	assert.Equal(t, "test_gotify_token", cfg.Notify.Gotify.Token)
	assert.Equal(t, 8, cfg.Notify.Gotify.Priority)
}

func TestGotifyConfig_BackwardCompatibility(t *testing.T) {
	// 旧配置文件没有 gotify 字段，应正常加载且使用默认值
	oldConfigYaml := `
rpc:
  enable: true
  bind: :8080
interval: 30
out_put_path: ./
notify:
  telegram:
    enable: false
  email:
    enable: false
`
	cfg, err := NewConfigWithBytes([]byte(oldConfigYaml))
	assert.NoError(t, err)
	assert.False(t, cfg.Notify.Gotify.Enable)
	assert.Equal(t, "", cfg.Notify.Gotify.ServerURL)
	assert.Equal(t, "", cfg.Notify.Gotify.Token)
	assert.Equal(t, 5, cfg.Notify.Gotify.Priority)

	// 配置文件包含 gotify 段但省略 priority 字段时，也应保持默认值 5
	partialGotifyYaml := `
rpc:
  enable: true
  bind: :8080
interval: 30
out_put_path: ./
notify:
  gotify:
    enable: true
    serverURL: "https://gotify.example.com"
    token: "app-token"
`
	partialCfg, err := NewConfigWithBytes([]byte(partialGotifyYaml))
	assert.NoError(t, err)
	assert.True(t, partialCfg.Notify.Gotify.Enable)
	assert.Equal(t, 5, partialCfg.Notify.Gotify.Priority)
}

func TestGotifyConfig_DefaultValuesAndJSON(t *testing.T) {
	cfg := NewConfig()
	assert.False(t, cfg.Notify.Gotify.Enable)
	assert.Equal(t, "", cfg.Notify.Gotify.ServerURL)
	assert.Equal(t, "", cfg.Notify.Gotify.Token)
	assert.Equal(t, 5, cfg.Notify.Gotify.Priority)

	cfg.Notify.Gotify = Gotify{
		Enable:    true,
		ServerURL: "http://127.0.0.1:8080",
		Token:     "app-token",
		Priority:  7,
	}
	data, err := json.Marshal(cfg.Notify)
	assert.NoError(t, err)
	assert.Contains(t, string(data), `"gotify":{"enable":true,"serverURL":"http://127.0.0.1:8080","token":"app-token","priority":7}`)
}

func TestSoopLiveAuth_LoadAndSet(t *testing.T) {
	cfgYaml := `
rpc:
  enable: true
  bind: :8080
interval: 20
out_put_path: ./
sooplive_auth:
  username: "tester"
  password: "secret"
`
	cfg, err := NewConfigWithBytes([]byte(cfgYaml))
	assert.NoError(t, err)
	assert.Equal(t, "tester", cfg.SoopLiveAuth.Username)
	assert.Equal(t, "secret", cfg.SoopLiveAuth.Password)
}

func TestBackfillLiveRoomNickName(t *testing.T) {
	const roomURL = "http://live.bilibili.com/123"

	// 每个子用例都基于临时配置文件，以便验证回填是否真正落盘。
	setup := func(t *testing.T, nickName string) string {
		t.Helper()
		configFile := filepath.Join(t.TempDir(), "config.yml")
		content := "rpc:\n  enable: true\nlive_rooms:\n  - url: " + roomURL + "\n"
		if nickName != "" {
			content += "    nick_name: " + nickName + "\n"
		}
		assert.NoError(t, os.WriteFile(configFile, []byte(content), 0644))

		cfg, err := NewConfigWithFile(configFile)
		assert.NoError(t, err)
		SetCurrentConfig(cfg)
		t.Cleanup(func() { SetCurrentConfig(NewConfig()) })
		return configFile
	}

	t.Run("空别名回填并持久化", func(t *testing.T) {
		configFile := setup(t, "")

		assert.NoError(t, BackfillLiveRoomNickName(roomURL, "原主播名"))

		room, err := GetCurrentConfig().GetLiveRoomByUrl(roomURL)
		assert.NoError(t, err)
		assert.Equal(t, "原主播名", room.NickName)

		content, err := os.ReadFile(configFile)
		assert.NoError(t, err)
		assert.Contains(t, string(content), "nick_name: 原主播名")
	})

	t.Run("非空别名不被覆盖", func(t *testing.T) {
		setup(t, "用户自定义")

		assert.NoError(t, BackfillLiveRoomNickName(roomURL, "平台新名"))

		room, err := GetCurrentConfig().GetLiveRoomByUrl(roomURL)
		assert.NoError(t, err)
		assert.Equal(t, "用户自定义", room.NickName)
	})

	t.Run("主播名为空不写入", func(t *testing.T) {
		setup(t, "")

		assert.NoError(t, BackfillLiveRoomNickName(roomURL, ""))

		room, err := GetCurrentConfig().GetLiveRoomByUrl(roomURL)
		assert.NoError(t, err)
		assert.Equal(t, "", room.NickName)
	})

	t.Run("房间不存在不报错", func(t *testing.T) {
		setup(t, "")

		assert.NoError(t, BackfillLiveRoomNickName("http://live.bilibili.com/999", "任意名称"))
	})

	// R3：手动清空别名等于「希望重新固化」，下一次取到主播名时应再次回填。
	t.Run("清空别名后可再次回填", func(t *testing.T) {
		setup(t, "")

		assert.NoError(t, BackfillLiveRoomNickName(roomURL, "首次固化"))
		room, err := GetCurrentConfig().GetLiveRoomByUrl(roomURL)
		assert.NoError(t, err)
		assert.Equal(t, "首次固化", room.NickName)

		// 模拟用户在前端手动清空别名
		_, err = UpdateWithRetry(func(c *Config) error {
			r, e := c.GetLiveRoomByUrl(roomURL)
			if e != nil {
				return e
			}
			r.NickName = ""
			return nil
		}, 3, 10*time.Millisecond)
		assert.NoError(t, err)

		assert.NoError(t, BackfillLiveRoomNickName(roomURL, "清空后新名"))
		room, err = GetCurrentConfig().GetLiveRoomByUrl(roomURL)
		assert.NoError(t, err)
		assert.Equal(t, "清空后新名", room.NickName)
	})
}

// TestLiveRoomLookupSemantics 覆盖索引命中、索引缺失/失效、房间不存在与重复 URL 的查找语义。
func TestLiveRoomLookupSemantics(t *testing.T) {
	const (
		roomA = "https://live.bilibili.com/1"
		roomB = "https://live.bilibili.com/2"
	)

	t.Run("索引命中走快速路径", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{{Url: roomA}, {Url: roomB}}}
		cfg.RefreshLiveRoomIndexCache()

		room, err := cfg.GetLiveRoomByUrl(roomB)
		assert.NoError(t, err)
		assert.Equal(t, roomB, room.Url)
	})

	t.Run("索引缺失时仍能按列表找到房间", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{{Url: roomA}, {Url: roomB}}}
		cfg.liveRoomIndexCache = map[string]int{} // 索引缺失

		room, err := cfg.GetLiveRoomByUrl(roomA)
		assert.NoError(t, err)
		assert.Equal(t, roomA, room.Url)
	})

	t.Run("索引失效时仍能按列表找到房间", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{{Url: roomA}, {Url: roomB}}}
		cfg.RefreshLiveRoomIndexCache()
		// 房间被移到别的下标，但索引仍指向旧位置，制造失效条目。
		cfg.LiveRooms = []LiveRoom{{Url: roomB, NickName: "先出现的"}, {Url: roomA, NickName: "后出现的"}}
		cfg.liveRoomIndexCache[roomA] = 99

		room, err := cfg.GetLiveRoomByUrl(roomA)
		assert.NoError(t, err)
		assert.Equal(t, "后出现的", room.NickName)
	})

	t.Run("房间不存在仍返回错误", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{{Url: roomA}}}
		cfg.RefreshLiveRoomIndexCache()

		_, err := cfg.GetLiveRoomByUrl("https://live.bilibili.com/404")
		assert.Error(t, err)
		_, err = cfg.PeekLiveRoomByUrl("https://live.bilibili.com/404")
		assert.Error(t, err)
	})

	t.Run("查找不写共享索引", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{{Url: roomA}}}
		cfg.liveRoomIndexCache = map[string]int{}

		_, err := cfg.GetLiveRoomByUrl(roomA)
		assert.NoError(t, err)
		assert.Empty(t, cfg.liveRoomIndexCache, "查找不得向共享索引写入")
	})

	// 重复 URL 时索引为「后者覆盖前者」，只读回退必须保持一致。
	t.Run("重复URL时索引与扫描取同一房间", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{
			{Url: roomA, NickName: "先出现的"},
			{Url: roomA, NickName: "后出现的"},
		}}
		cfg.RefreshLiveRoomIndexCache()

		indexed, err := cfg.GetLiveRoomByUrl(roomA)
		assert.NoError(t, err)
		assert.Equal(t, "后出现的", indexed.NickName)

		peeked, err := cfg.PeekLiveRoomByUrl(roomA)
		assert.NoError(t, err)
		assert.Equal(t, indexed.NickName, peeked.NickName, "只读扫描与索引命中必须取同一房间")
	})

	t.Run("索引缺失时重复URL仍取末个", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{
			{Url: roomA, NickName: "先出现的"},
			{Url: roomA, NickName: "后出现的"},
		}}
		cfg.liveRoomIndexCache = map[string]int{}

		room, err := cfg.GetLiveRoomByUrl(roomA)
		assert.NoError(t, err)
		assert.Equal(t, "后出现的", room.NickName)
	})

	t.Run("刷新索引弃用被删房间的陈旧条目", func(t *testing.T) {
		cfg := &Config{LiveRooms: []LiveRoom{{Url: roomA}, {Url: roomB}}}
		cfg.RefreshLiveRoomIndexCache()
		cfg.LiveRooms = []LiveRoom{{Url: roomB}}
		cfg.RefreshLiveRoomIndexCache()

		assert.NotContains(t, cfg.liveRoomIndexCache, roomA)
		assert.NotContains(t, cfg.liveRoomIndexCache, "")
		_, err := cfg.GetLiveRoomByUrl(roomA)
		assert.Error(t, err)
	})
}

// TestConcurrentLiveRoomLookup 覆盖并发命中、索引缺失/失效与配置替换下的查找路径。
// 必须在 -race 下运行：修复前 miss fallback 会重建共享索引，触发并发 map 读写。
func TestConcurrentLiveRoomLookup(t *testing.T) {
	const roomCount = 8

	buildCfg := func(mode int) *Config {
		rooms := make([]LiveRoom, 0, roomCount)
		for i := range roomCount {
			rooms = append(rooms, LiveRoom{Url: fmt.Sprintf("https://live.bilibili.com/%d", i)})
		}
		cfg := &Config{LiveRooms: rooms}
		switch mode {
		case 0:
			cfg.RefreshLiveRoomIndexCache()
		case 1:
			cfg.liveRoomIndexCache = map[string]int{} // 全量缺失
		case 2: // 部分失效：指向不存在的下标
			cfg.RefreshLiveRoomIndexCache()
			cfg.liveRoomIndexCache[rooms[3].Url] = 999
		}
		return cfg
	}

	SetCurrentConfig(buildCfg(0))
	t.Cleanup(func() { SetCurrentConfig(NewConfig()) })

	var wg sync.WaitGroup
	stop := make(chan struct{})

	// 并发读：命中、索引缺失、索引失效、房间不存在，并经由发布配置读取。
	for g := range 8 {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			mode := g % 4
			for {
				select {
				case <-stop:
					return
				default:
				}
				cfg := buildCfg(mode)
				for i := range roomCount {
					url := fmt.Sprintf("https://live.bilibili.com/%d", i)
					if _, err := cfg.GetLiveRoomByUrl(url); err != nil {
						t.Errorf("查找已存在的房间失败: %v", err)
						return
					}
				}
				if _, err := cfg.GetLiveRoomByUrl("https://live.bilibili.com/404"); err == nil {
					t.Error("查找不存在的房间应返回错误")
					return
				}
				if cfg := GetCurrentConfig(); cfg != nil {
					_, _ = cfg.GetLiveRoomByUrl("https://live.bilibili.com/404")
				}
			}
		}(g)
	}

	// 并发更新：每次复制-修改-发布，旧配置在此期间仍被上面的读协程访问。
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			if _, err := UpdateTransient(func(c *Config) error {
				// 故意留下失效索引：只允许发布前刷新来修正。
				c.liveRoomIndexCache[fmt.Sprintf("https://live.bilibili.com/%d", roomCount-1)] = 999
				return nil
			}); err != nil {
				t.Errorf("配置更新失败: %v", err)
				return
			}
		}
	}()

	time.Sleep(200 * time.Millisecond)
	close(stop)
	wg.Wait()
}

// Helper functions for pointer conversion
func intPtr(i int) *int {
	return &i
}

func stringPtr(s string) *string {
	return &s
}

func TestVideoSplitValidationAtAllConfigLevels(t *testing.T) {
	for _, strategies := range []VideoSplitStrategies{
		{MaxDuration: -1},
		{MaxDuration: 200 * time.Millisecond},
		{MaxDuration: 59 * time.Second},
		{MaxFileSize: -1},
	} {
		for _, level := range []string{"全局", "平台", "房间"} {
			t.Run(level+"/"+strategies.MaxDuration.String()+"/"+strategies.MaxFileSize.String(), func(t *testing.T) {
				cfg := NewConfig()
				switch level {
				case "全局":
					cfg.VideoSplitStrategies = strategies
				case "平台":
					cfg.PlatformConfigs["bilibili"] = PlatformConfig{OverridableConfig: OverridableConfig{VideoSplitStrategies: &strategies}}
					assert.Error(t, cfg.ValidatePlatformConfigs())
				case "房间":
					cfg.LiveRooms = []LiveRoom{{Url: "https://live.bilibili.com/1", OverridableConfig: OverridableConfig{VideoSplitStrategies: &strategies}}}
				}
				assert.Error(t, cfg.Verify())
			})
		}
	}
	assert.NoError(t, (VideoSplitStrategies{}).Validate())
	assert.NoError(t, (VideoSplitStrategies{MaxDuration: time.Minute}).Validate())
}

func TestDouyinStreamPreferenceInheritance(t *testing.T) {
	cfg := Config{StreamPreference: StreamPreference{
		Quality: stringPtr("real_origin"), Attributes: &map[string]string{"format_name": "flv"},
	}}
	room := &LiveRoom{Url: "https://live.douyin.com/123"}
	assert.Equal(t, cfg.StreamPreference, cfg.ResolveConfigForRoom(room, "douyin").StreamPreference)
	cfg.PlatformConfigs = map[string]PlatformConfig{"douyin": {
		OverridableConfig: OverridableConfig{StreamPreference: &StreamPreference{Quality: stringPtr("origin")}},
	}}
	room.StreamPreference = &StreamPreference{Attributes: &map[string]string{"format_name": "hls"}}
	got := cfg.ResolveConfigForRoom(room, "douyin").StreamPreference
	assert.Equal(t, stringPtr("origin"), got.Quality)
	assert.Equal(t, room.StreamPreference.Attributes, got.Attributes)
}
