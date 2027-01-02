package stat

import (
	"errors"
	"fmt"
	"io/fs"
	"sort"
	"strings"

	"qmicode-go/app/config"
	appsess "qmicode-go/app/session"
	"qmicode-go/codelib/session"
)

type QmiCodeStat struct {
	total      session.LLMMessageStatistics
	modelStats map[string]session.LLMMessageStatistics
}

// 统计QmiCode的所有会话的Token用量
// 遍历会话目录下全部会话的消息树（包括历史分支，而不仅是当前上下文），
// 累加每条assistant消息的统计信息，并按模型ID分组。
func Stat(conf config.Config, from int64) (QmiCodeStat, error) {
	result := QmiCodeStat{
		modelStats: make(map[string]session.LLMMessageStatistics),
	}

	names, err := appsess.ListSessions(conf)
	if err != nil {
		// 会话目录还不存在（未安装/从未运行过）时，视为没有任何会话
		if errors.Is(err, fs.ErrNotExist) {
			return result, nil
		}
		return result, err
	}

	for _, name := range names {
		sess := session.NewLLMSession(name)
		// 单个会话文件损坏/不可读时跳过，不影响其余会话的统计
		if err := appsess.LoadSession(conf, name, sess); err != nil {
			continue
		}
		// 只有assistant消息带有统计信息（Statistics），其余消息直接跳过
		for _, node := range sess.MessagesTree.Nodes {
			if node.Message == nil || node.Message.Statistics == nil || node.Message.Statistics.Time < from {
				continue
			}
			s := *node.Message.Statistics
			result.total.CachedInput += s.CachedInput
			result.total.Input += s.Input
			result.total.Output += s.Output

			modelStat := result.modelStats[s.ModelId]
			modelStat.ModelId = s.ModelId
			modelStat.CachedInput += s.CachedInput
			modelStat.Input += s.Input
			modelStat.Output += s.Output
			result.modelStats[s.ModelId] = modelStat
		}
	}

	return result, nil
}

// String 渲染统计报告：总计Token用量 + 按模型分组的明细（按总token数降序）
func (s QmiCodeStat) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Total token usage:\n")
	fmt.Fprintf(&b, "  input:  %d\n", s.total.Input)
	fmt.Fprintf(&b, "  output: %d\n", s.total.Output)
	fmt.Fprintf(&b, "  cached: %d\n", s.total.CachedInput)

	type modelEntry struct {
		modelId string
		st      session.LLMMessageStatistics
	}
	entries := make([]modelEntry, 0, len(s.modelStats))
	for id, st := range s.modelStats {
		entries = append(entries, modelEntry{modelId: id, st: st})
	}
	// map遍历顺序随机，按总token数降序、模型ID升序排序，保证输出稳定
	sort.Slice(entries, func(i, j int) bool {
		ti := entries[i].st.Input + entries[i].st.Output + entries[i].st.CachedInput
		tj := entries[j].st.Input + entries[j].st.Output + entries[j].st.CachedInput
		if ti != tj {
			return ti > tj
		}
		return entries[i].modelId < entries[j].modelId
	})

	b.WriteString("By model:\n")
	for _, e := range entries {
		fmt.Fprintf(&b, "  %s: input=%d output=%d cached=%d\n",
			e.modelId, e.st.Input, e.st.Output, e.st.CachedInput)
	}
	return b.String()
}
