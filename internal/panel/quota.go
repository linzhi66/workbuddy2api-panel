// SPDX-FileCopyrightText: 2026 yreidev 与贡献者（见 NOTICE）
// SPDX-License-Identifier: AGPL-3.0-only
// 复制或改写本文件须保留以上声明，并按 NOTICE 的署名条款注明出处：https://github.com/yreidev/workbuddy2api-panel

// 账号用量上限（见 pool/quota.go）：账号详情里整份保存每天和总量的 token 上限，
// 单位百万 token，0 = 不限。到上限的号退出选号，次日北京时间 00:00 恢复每天配额。

package panel

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
)

// quotaMaxMillions 上限的最大值（百万 token），即 1e12 token：超过这个数面板也填不出来，
// 按下限做防御，避免把 int64 撑爆或误填一个天文数字。
const quotaMaxMillions = 1e6

// quotaInput 请求体：每天 / 总量上限，单位百万 token，0 = 不限。两个字段都必填（整份提交）。
type quotaInput struct {
	DailyLimit *float64 `json:"daily_limit"`
	TotalLimit *float64 `json:"total_limit"`
}

// millionsToTokens 把百万 token 换算成原始 token 数，非法值报错（负数、NaN、无穷、超上限）。
func millionsToTokens(v float64, field string) (int64, error) {
	switch {
	case math.IsNaN(v) || math.IsInf(v, 0):
		return 0, fmt.Errorf("%s 不是有效数字", field)
	case v < 0:
		return 0, fmt.Errorf("%s 不能是负数（0 = 不限）", field)
	case v > quotaMaxMillions:
		return 0, fmt.Errorf("%s 最多 %g 百万 token", field, float64(quotaMaxMillions))
	}
	return int64(math.Round(v * 1e6)), nil
}

// accountQuota POST /panel/api/accounts/{uid}/quota：整份替换号每天 / 总量的用量上限，
// 请求体 {"daily_limit":1.5,"total_limit":0}（百万 token，0 = 不限）。
func (p *Panel) accountQuota(w http.ResponseWriter, r *http.Request) {
	uid := r.PathValue("uid")
	var body quotaInput
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.DailyLimit == nil || body.TotalLimit == nil {
		writeErr(w, http.StatusBadRequest, "请求体要有 daily_limit 和 total_limit（百万 token，0 = 不限）")
		return
	}
	daily, err := millionsToTokens(*body.DailyLimit, "每天上限")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	total, err := millionsToTokens(*body.TotalLimit, "总量上限")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !p.cfg.Pool.SetQuota(uid, daily, total) {
		writeErr(w, http.StatusNotFound, errAccountNotFound.Error())
		return
	}
	log.Printf("panel: 号 uid=%s 的用量上限改成 每天=%d 总量=%d token（0 = 不限）", uid, daily, total)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"daily_limit": float64(daily) / 1e6,
		"total_limit": float64(total) / 1e6,
	})
}
