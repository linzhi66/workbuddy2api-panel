// SPDX-FileCopyrightText: 2026 yreidev 与贡献者（见 NOTICE）
// SPDX-License-Identifier: AGPL-3.0-only
// 复制或改写本文件须保留以上声明，并按 NOTICE 的署名条款注明出处：https://github.com/yreidev/workbuddy2api-panel

package panel

import (
	"math"
	"net/http"
	"testing"

	"github.com/yreidev/workbuddy2api-panel/internal/pool"
)

// TestMillionsToTokens 百万 token → 原始 token：正常换算、四舍五入、非法值报错。
func TestMillionsToTokens(t *testing.T) {
	cases := []struct {
		in   float64
		want int64
	}{
		{0, 0},
		{1, 1_000_000},
		{1.5, 1_500_000},
		{0.000001, 1},
		{12.3456789, 12_345_679},
	}
	for _, c := range cases {
		got, err := millionsToTokens(c.in, "上限")
		if err != nil || got != c.want {
			t.Errorf("millionsToTokens(%v) = %d, %v；想要 %d", c.in, got, err, c.want)
		}
	}
	for _, bad := range []float64{-1, math.NaN(), math.Inf(1), math.Inf(-1), 1e7} {
		if _, err := millionsToTokens(bad, "上限"); err == nil {
			t.Errorf("millionsToTokens(%v) 应报错", bad)
		}
	}
}

// TestAccountQuota 整份保存每天 / 总量上限：字段必填、非法值 400、号不存在 404，
// 成功后的值能从总览读回；0 = 不限。
func TestAccountQuota(t *testing.T) {
	p, _ := newPanelFor(t, Config{})
	p.cfg.Pool.Add(taskTestAuth("u1", "一号"))

	rec := postJSON(t, p, "/panel/api/accounts/u1/quota", `{"daily_limit":1.5,"total_limit":10}`)
	autoWantCode(t, rec, http.StatusOK)
	out := autoDecode(t, rec)
	if out["daily_limit"] != 1.5 || out["total_limit"] != 10.0 {
		t.Fatalf("返回 = %v", out)
	}
	if st := mustStatus(t, p, "u1"); st.DailyLimit != 1.5 || st.TotalLimit != 10 {
		t.Fatalf("号状态 = %+v", st)
	}

	// 0 = 不限。
	autoWantCode(t, postJSON(t, p, "/panel/api/accounts/u1/quota", `{"daily_limit":0,"total_limit":0}`), http.StatusOK)
	if st := mustStatus(t, p, "u1"); st.DailyLimit != 0 || st.TotalLimit != 0 {
		t.Fatalf("清零后 = %+v", st)
	}

	// 字段缺一不可、负数、NaN 一律 400，且不改动原值。
	p.cfg.Pool.SetQuota("u1", 3_000_000, 0)
	for _, body := range []string{
		`{`,
		`{"daily_limit":1}`,
		`{"total_limit":1}`,
		`{"daily_limit":-1,"total_limit":0}`,
		`{"daily_limit":1,"total_limit":1e9}`,
	} {
		autoWantCode(t, postJSON(t, p, "/panel/api/accounts/u1/quota", body), http.StatusBadRequest)
	}
	if st := mustStatus(t, p, "u1"); st.DailyLimit != 3 || st.TotalLimit != 0 {
		t.Fatalf("非法请求不该改值: %+v", st)
	}

	autoWantCode(t, postJSON(t, p, "/panel/api/accounts/nope/quota", `{"daily_limit":1,"total_limit":1}`), http.StatusNotFound)
}

// TestOverviewQuotaCount 总览的 quota_exhausted 计数：满额的号算一栏，不算进 cooling。
func TestOverviewQuotaCount(t *testing.T) {
	p, _ := newPanelFor(t, Config{})
	p.cfg.Pool.Add(taskTestAuth("u1", "一号"))
	p.cfg.Pool.Add(taskTestAuth("u2", "二号"))
	p.cfg.Pool.SetQuota("u2", 100, 0)
	p.cfg.Pool.RecordTokenUsage("u2", pool.TokenUsageDelta{HasTotalTokens: true, TotalTokens: 100})

	rec := get(p, http.MethodGet, "/panel/api/overview")
	autoWantCode(t, rec, http.StatusOK)
	out := autoDecode(t, rec)
	if out["quota_exhausted"] != 1.0 {
		t.Fatalf("quota_exhausted = %v", out["quota_exhausted"])
	}
	if out["cooling"] != 0.0 {
		t.Fatalf("满额不该算进 cooling: cooling = %v", out["cooling"])
	}
	if out["healthy"] != 1.0 {
		t.Fatalf("healthy = %v", out["healthy"])
	}
}
