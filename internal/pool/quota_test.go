// SPDX-FileCopyrightText: 2026 yreidev 与贡献者（见 NOTICE）
// SPDX-License-Identifier: AGPL-3.0-only
// 复制或改写本文件须保留以上声明，并按 NOTICE 的署名条款注明出处：https://github.com/yreidev/workbuddy2api-panel

package pool

import (
	"testing"
	"time"

	"github.com/yreidev/workbuddy2api-panel/internal/auth"
)

// TestSetQuota 设置上限、0 = 不限、号不存在返回 false；同时校验 Status 的暴露口径
// （上限按百万 token，用量按原始 token）。
func TestSetQuota(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	if !p.SetQuota("u1", 2_000_000, 10_000_000) {
		t.Fatal("存在的号应返回 true")
	}
	st, _ := p.Status("u1")
	if st.DailyLimit != 2 || st.TotalLimit != 10 {
		t.Errorf("上限应按百万 token 暴露: daily=%v total=%v", st.DailyLimit, st.TotalLimit)
	}
	if st.DailyUsed != 0 || st.QuotaExhausted {
		t.Errorf("还没用量，不该满: used=%d exhausted=%v", st.DailyUsed, st.QuotaExhausted)
	}
	if p.SetQuota("nope", 1, 1) {
		t.Error("不存在的号应返回 false")
	}
	// 负数钳到 0（= 不限）。
	p.SetQuota("u1", -1, -1)
	if st, _ := p.Status("u1"); st.DailyLimit != 0 || st.TotalLimit != 0 {
		t.Errorf("负数应钳成 0: %+v", st)
	}
}

// TestQuotaExhaustedLimits 达到每天 / 总量上限即不再 healthy、不再参与选号；0 = 不限永远不拦。
func TestQuotaExhaustedLimits(t *testing.T) {
	now := time.Now()

	// 每天上限 1000：用满 1000 后不健康。
	e := &entry{dailyLimit: 1000, dayKey: cstDay(now), dayTokens: 999}
	if e.quotaExhausted(now) {
		t.Fatal("999 < 1000 不该满")
	}
	e.dayTokens = 1000
	if !e.quotaExhausted(now) || e.healthy(now) {
		t.Fatal("每天用量到上限后应 quotaExhausted 且不 healthy")
	}

	// 总量上限 500：累计 token 到 500 即满，与当天无关。
	e = &entry{totalLimit: 500, tokenUsage: TokenUsage{TotalTokens: 500}}
	if !e.quotaExhausted(now) || e.healthy(now) {
		t.Fatal("总量到上限后应满且不健康")
	}

	// 都设 0：永远不拦。
	e = &entry{tokenUsage: TokenUsage{TotalTokens: 1 << 40}}
	if e.quotaExhausted(now) || !e.healthy(now) {
		t.Fatal("0 = 不限，不该拦")
	}
}

// TestDayTokensRollover 跨北京日后当天用量读作 0（哪怕 dayTokens 还是昨天的旧值），
// 记账时再归零重算。
func TestDayTokensRollover(t *testing.T) {
	yesterday := time.Date(2026, 11, 27, 23, 59, 0, 0, cst)
	today := yesterday.Add(2 * time.Minute)
	e := &entry{dailyLimit: 100, dayKey: cstDay(yesterday), dayTokens: 100}
	if !e.quotaExhausted(yesterday) {
		t.Fatal("当天用满应判定为满")
	}
	if e.quotaExhausted(today) {
		t.Fatal("跨日后应视为已用 0，不该还在满")
	}
	if got := e.dayTokensOn(today); got != 0 {
		t.Errorf("跨日读侧应返回 0，得到 %d", got)
	}
	// 记账：先归零再累加。
	e.addDayTokens(30, today)
	if e.dayKey != cstDay(today) || e.dayTokens != 30 {
		t.Errorf("记账应重新起算: dayKey=%s dayTokens=%d", e.dayKey, e.dayTokens)
	}
}

// TestQuotaSkipsPick 每天用满的号不能从 pick 里被选中，放开上限后立刻回池。
func TestQuotaSkipsPick(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	p.SetQuota("u1", 1000, 0)
	p.RecordTokenUsage("u1", TokenUsageDelta{HasTotalTokens: true, TotalTokens: 1000})
	if got := p.Pick(); got != nil {
		t.Fatalf("用满的号不该被选中: %v", got.UID)
	}
	// 调高上限即恢复。
	p.SetQuota("u1", 2000, 0)
	if got := p.Pick(); got == nil {
		t.Fatal("调高上限后应能选中")
	}
}

// TestQuotaSkipsFallback 全池都用满时，全冷却兜底也不该把满额的号捞回来。
func TestQuotaSkipsFallback(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	p.SetQuota("u1", 100, 0)
	p.RecordTokenUsage("u1", TokenUsageDelta{HasTotalTokens: true, TotalTokens: 100})
	// 给它一个今后的软冷却，逼选号走兜底路径。
	p.Cooldown("u1", CoolSoft, time.Minute, "429 rate limit")
	if got := p.Pick(); got != nil {
		t.Fatalf("满额号连兜底也不该被选中: %v", got.UID)
	}
}

// TestQuotaSkipsLivenessDue 满额的号不进定时测活队列（避免白烧 token）。
func TestQuotaSkipsLivenessDue(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"})
	p.CooldownSoftRate("u1", time.Minute, time.Time{}, "429 rate limit")
	if got := p.LivenessDue(time.Now()); len(got) != 1 {
		t.Fatalf("冷却中的号应在测活队列: %v", got)
	}
	p.SetQuota("u1", 100, 0)
	p.RecordTokenUsage("u1", TokenUsageDelta{HasTotalTokens: true, TotalTokens: 100})
	if got := p.LivenessDue(time.Now()); len(got) != 0 {
		t.Fatalf("满额的号不该进测活队列: %v", got)
	}
}

// TestQuotaPersists 限额与当天用量跨重启保留；日期校验保证昨天残留进度不会误拦今天。
func TestQuotaPersists(t *testing.T) {
	dir := t.TempDir()
	fp := dir + "/state.json"
	p := New(fp)
	p.Add(&auth.Auth{UID: "u1"})
	p.SetQuota("u1", 2_000_000, 8_000_000)
	p.RecordTokenUsage("u1", TokenUsageDelta{HasTotalTokens: true, TotalTokens: 1_234_567})
	p.Flush()

	p2 := New(fp)
	p2.Add(&auth.Auth{UID: "u1"})
	e := p2.byUID["u1"]
	if e.dailyLimit != 2_000_000 || e.totalLimit != 8_000_000 {
		t.Errorf("重启后上限丢失: daily=%d total=%d", e.dailyLimit, e.totalLimit)
	}
	if e.dayTokens != 1_234_567 || e.dayKey != cstDay(time.Now()) {
		t.Errorf("重启后当天用量丢失: dayTokens=%d dayKey=%s", e.dayTokens, e.dayKey)
	}
}

// TestQuotaCounts 用量满的号在分开口径里单独计数，在合并口径里算进 cooling。
func TestQuotaCounts(t *testing.T) {
	p := New("")
	p.Add(&auth.Auth{UID: "u1"}) // 健康
	p.Add(&auth.Auth{UID: "u2"}) // 用量满
	p.SetQuota("u2", 100, 0)
	p.RecordTokenUsage("u2", TokenUsageDelta{HasTotalTokens: true, TotalTokens: 100})

	total, healthy, cooling, disabled, _, _, quota, _ := p.CountsDetailedWithPaused()
	if total != 2 || healthy != 1 || cooling != 0 || disabled != 0 || quota != 1 {
		t.Fatalf("分开口径 = %d/%d/%d/%d/%d，应为 2/1/0/0/1", total, healthy, cooling, disabled, quota)
	}
	// 合并口径（/status 契约）：满额算进 cooling。
	if _, h, c, _, _ := p.CountsDetailed(); h != 1 || c != 1 {
		t.Fatalf("合并口径 healthy=%d cooling=%d，应为 1/1", h, c)
	}
}
