// SPDX-FileCopyrightText: 2026 yreidev 与贡献者（见 NOTICE）
// SPDX-License-Identifier: AGPL-3.0-only
// 复制或改写本文件须保留以上声明，并按 NOTICE 的署名条款注明出处：https://github.com/yreidev/workbuddy2api-panel

// 账号用量上限（面板账号详情里设）：每个号可以设每天和总量的 token 上限，到上限的号
// 退出选号，次日北京时间 00:00 自动恢复每天配额。0 = 不限。
//
// 口径说明：
//   - 「每天」按北京时间 00:00 切日，与客户端密钥的每天上限（internal/apikeys）一致；
//   - 「总量」按这个号的终身累计 token（entry.tokenUsage.TotalTokens，即面板上展示的累计值），
//     所以老账号的历史用量计入总量；调高上限或设 0 即恢复；
//   - 只拦对话请求：签到 / 活跃上报 / 保活 / 余额刷新不消耗 token，照常进行——它们正是
//     让号保持可用的手段，不因为配额用完而停掉。
package pool

import "time"

// cst 每天上限的日切时区（北京时间），与 internal/apikeys 同口径，不看容器时区。
var cst = time.FixedZone("CST", 8*60*60)

// cstDay 北京时间下的日期串（"2006-01-02"），用作 entry.dayKey。
func cstDay(t time.Time) string { return t.In(cst).Format("2006-01-02") }

// dayTokensOn 返回 now 所在北京日的已用 token：dayKey 不是今天就当 0（日切在读侧完成，
// 因此可在 RLock 下安全调用，不需要写状态）。
func (e *entry) dayTokensOn(now time.Time) int64 {
	if e.dayKey != cstDay(now) {
		return 0
	}
	return e.dayTokens
}

// quotaExhausted 报告账号此刻是否已达用量上限（每天或总量任一）。0 = 该条不限。
//
// 每天上限只在 dayKey 与 now 同一天时才比较；跨日读侧即视为已用 0，即使 dayTokens
// 还是昨天的旧值也不会误判（写入侧 RecordTokenUsage 会在下次记账时归零）。
func (e *entry) quotaExhausted(now time.Time) bool {
	if e.totalLimit > 0 && e.tokenUsage.TotalTokens >= e.totalLimit {
		return true
	}
	if e.dailyLimit > 0 && e.dayTokensOn(now) >= e.dailyLimit {
		return true
	}
	return false
}

// addDayTokens 把本次消耗计入当日用量，并在跨北京日时先归零。只记正数（失败请求的
// 空 delta 不会走到这里）。调用方必须已持有 p.mu 写锁（RecordTokenUsage 内调用）。
func (e *entry) addDayTokens(n int64, now time.Time) {
	if n <= 0 {
		return
	}
	if day := cstDay(now); e.dayKey != day {
		e.dayKey = day
		e.dayTokens = 0
	}
	e.dayTokens += n
}

// clampNonNeg 把持久化读回来的负数钳到 0（手改文件或旧数据可能带负值）。
func clampNonNeg(n int64) int64 {
	if n < 0 {
		return 0
	}
	return n
}

// SetQuota 设置账号的每天 / 总量用量上限（单位 token，0 = 不限）。号不存在返回 false。
// 调用方负责把面板上的「百万 token」换算成原始 token 数并校验范围。
func (p *Pool) SetQuota(uid string, daily, total int64) bool {
	if daily < 0 {
		daily = 0
	}
	if total < 0 {
		total = 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	e, ok := p.byUID[uid]
	if !ok {
		return false
	}
	if e.dailyLimit != daily || e.totalLimit != total {
		e.dailyLimit = daily
		e.totalLimit = total
		p.dirty.Store(true)
	}
	return true
}
