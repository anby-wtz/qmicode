package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"qmicode-go/app/config"
	coresess "qmicode-go/codelib/session"
)

func SaveSession(conf config.Config, sess *coresess.LLMSession) error {
	jsonBytes, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	file, err := os.Create(conf.GetSessionPath(sess.Name))
	if err != nil {
		return err
	}
	defer file.Close()
	_, err = file.Write(jsonBytes)
	return err
}

// ListSessions 返回会话目录中全部会话的名称，按对应 json 文件的修改时间
// 降序排列，最近修改的会话排在最前面。Stat 失败的文件按零时间处理，排在最后。
func ListSessions(conf config.Config) ([]string, error) {
	files, err := os.ReadDir(conf.GetSessionDirPath())
	if err != nil {
		return nil, err
	}
	type sessionFile struct {
		name    string
		modTime time.Time
	}
	sessionFiles := make([]sessionFile, 0, len(files))
	for _, file := range files {
		if file.IsDir() || filepath.Ext(file.Name()) != ".json" {
			continue
		}
		var modTime time.Time
		if info, statErr := file.Info(); statErr == nil {
			modTime = info.ModTime()
		}
		sessionFiles = append(sessionFiles, sessionFile{
			name:    strings.TrimSuffix(file.Name(), ".json"),
			modTime: modTime,
		})
	}
	sort.SliceStable(sessionFiles, func(i, j int) bool {
		return sessionFiles[i].modTime.After(sessionFiles[j].modTime)
	})
	sessions := make([]string, 0, len(sessionFiles))
	for _, file := range sessionFiles {
		sessions = append(sessions, file.name)
	}
	return sessions, nil

}

// 加载并替换sess指针指向的内容
func LoadSession(conf config.Config, name string, sess *coresess.LLMSession) error {
	file, err := os.Open(conf.GetSessionPath(name))
	if err != nil {
		return err
	}
	defer file.Close()
	decoder := json.NewDecoder(file)
	return decoder.Decode(sess)
}

func RenameSession(conf config.Config, sess *coresess.LLMSession, newName string) error {
	oldName := sess.Name
	err := os.Rename(conf.GetSessionPath(oldName), conf.GetSessionPath(newName))
	if err != nil {
		return err
	}
	sess.Name = newName
	return nil
}
