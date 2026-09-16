package pipeline

import "testing"

// TestInferUploadPathInfo_DefaultVideoLayout 回归验证默认布局下手动上传的
// Platform/HostName 推断：相对路径为 <平台>/<主播>/videos/<文件>，
// parts[0] 仍是平台、parts[1] 仍是主播，videos 段位于 index 2 不影响兜底推断。
func TestInferUploadPathInfo_DefaultVideoLayout(t *testing.T) {
	cases := []struct {
		relPath      string
		wantPlatform string
		wantHost     string
	}{
		{"bilibili/up主/videos/2026-09-15_主播_直播间.flv", "bilibili", "up主"},
		{"douyin/host/videos/record.flv", "douyin", "host"},
		// 无方括号文件名时仍能从目录推断（兜底策略）
		{"bilibili/up/videos/record.flv", "bilibili", "up"},
		// 带 videos/ 前缀的目录深度变化不改变前两段语义
		{"platform/host/videos/sub/record.mp4", "platform", "host"},
	}
	for _, c := range cases {
		platform, host := inferUploadPathInfo(c.relPath)
		if platform != c.wantPlatform || host != c.wantHost {
			t.Fatalf("inferUploadPathInfo(%q) = (%q, %q), want (%q, %q)",
				c.relPath, platform, host, c.wantPlatform, c.wantHost)
		}
	}
}

// TestInferUploadPathInfo_FileNameBrackets 验证文件名方括号解析优先级不依赖目录。
func TestInferUploadPathInfo_FileNameBrackets(t *testing.T) {
	platform, host := inferUploadPathInfo("bilibili/x/videos/[2026-09-15][主播A][直播间B].flv")
	if platform != "bilibili" {
		t.Fatalf("platform = %q, want bilibili", platform)
	}
	if host != "主播A" {
		t.Fatalf("host = %q, want 主播A（第二个方括号为主播名）", host)
	}
}
