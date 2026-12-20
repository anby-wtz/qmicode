package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"qmicode-go/app/config"
)

// TestListSessionsSortsByModTime 验证会话列表按对应 json 文件的修改时间降序排列，
// 且非 json 文件被忽略。
func TestListSessionsSortsByModTime(t *testing.T) {
	workDir := t.TempDir()
	conf := config.Config{WorkDir: workDir, SessionDir: "sessions"}
	sessionDir := conf.GetSessionDirPath()
	if err := os.MkdirAll(sessionDir, 0755); err != nil {
		t.Fatalf("创建会话目录失败: %v", err)
	}

	base := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	touch := func(name string, offset time.Duration) string {
		path := filepath.Join(sessionDir, name+".json")
		if err := os.WriteFile(path, []byte("{}"), 0644); err != nil {
			t.Fatalf("写入会话文件失败: %v", err)
		}
		modTime := base.Add(offset)
		if err := os.Chtimes(path, modTime, modTime); err != nil {
			t.Fatalf("修改文件时间失败: %v", err)
		}
		return name
	}
	oldest := touch("old", 0)
	newest := touch("new", 2*time.Hour)
	middle := touch("mid", 1*time.Hour)
	// 非 json 文件应被忽略。
	if err := os.WriteFile(filepath.Join(sessionDir, "readme.txt"), []byte("x"), 0644); err != nil {
		t.Fatalf("写入非会话文件失败: %v", err)
	}

	sessions, err := ListSessions(conf)
	if err != nil {
		t.Fatalf("ListSessions 失败: %v", err)
	}
	want := []string{newest, middle, oldest}
	if len(sessions) != len(want) {
		t.Fatalf("会话数量 = %d (%v)，期望 %d (%v)", len(sessions), sessions, len(want), want)
	}
	for i := range want {
		if sessions[i] != want[i] {
			t.Errorf("sessions[%d] = %q，期望 %q", i, sessions[i], want[i])
		}
	}
}