// Package windsurf reports Windsurf daily/weekly quota usage. Sources, in order:
//  1. a manual session bundle (`tally keys set windsurf` with the JSON produced by the
//     console snippet in docs) → GetPlanStatus ConnectRPC/protobuf endpoint (live);
//  2. Windsurf's local state.vscdb cache `windsurf.settings.cachedPlanInfo`
//     (updated only while Windsurf runs; may be stale).
//
// Port of CodexBar Providers/Windsurf.
package windsurf

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

const id = "windsurf"

var planStatusURL = "https://windsurf.com/_backend/exa.seat_management_pb.SeatManagementService/GetPlanStatus"

func init() {
	core.Register(&idekit.Provider{
		Meta: core.Info{
			ID:          id,
			Name:        "Windsurf",
			Kinds:       []core.Kind{core.KindLocalAuth, core.KindAPIKey},
			DefaultOn:   true,
			Description: "Windsurf daily/weekly quota % and plan",
			Docs:        "Reads Windsurf's local plan cache (state.vscdb); for live data `tally keys set windsurf` with the devin_* session JSON bundle",
		},
		DetectFn: func(env *core.Env) bool {
			return idekit.HasKey(env) || idekit.Exists(dbPath(env))
		},
		CollectFn: collect,
	})
}

func dbPath(env *core.Env) string {
	return filepath.Join(idekit.AppSupport(env, "Windsurf"), "User", "globalStorage", "state.vscdb")
}

// Prices (USD/month) by lowercased plan name.
var planPrices = map[string]float64{"pro": 15, "teams": 30}

func price(plan string) *float64 {
	p := strings.ToLower(strings.TrimSpace(plan))
	p = strings.TrimPrefix(p, "windsurf ")
	return idekit.Price(planPrices[p])
}

func billing(plan string) string {
	switch strings.ToLower(strings.TrimSpace(plan)) {
	case "":
		return core.BillingUnknown
	case "free":
		return core.BillingFree
	}
	return core.BillingSubscription
}

func collect(ctx context.Context, env *core.Env) (*core.Result, error) {
	var webErr error
	if raw := idekit.Key(env); raw != "" {
		auth, err := parseBundle(raw)
		if err == nil {
			st, err2 := fetchPlanStatus(ctx, env, auth)
			if err2 == nil {
				return st.result(auth.AccountID), nil
			}
			webErr = err2
		} else {
			webErr = err
		}
	}
	info, err := readLocal(env)
	if err != nil {
		if webErr != nil {
			return nil, idekit.Errf(id, "web: %v; local: %v", webErr, err)
		}
		return nil, idekit.Errf(id, "%v", err)
	}
	if webErr != nil {
		idekit.Logf(env, "windsurf: web API failed (%v); using local cache", webErr)
	}
	return info.result(), nil
}

/* ───────── manual session bundle + GetPlanStatus ───────── */

type sessionAuth struct {
	SessionToken, Auth1Token, AccountID, PrimaryOrgID string
}

func parseBundle(raw string) (sessionAuth, error) {
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		return sessionAuth{}, fmt.Errorf("credential is not the JSON session bundle: %w", err)
	}
	pick := func(keys ...string) string {
		for _, k := range keys {
			switch v := m[k].(type) {
			case string:
				if strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			case map[string]any: // localStorage values may be JSON objects with a "value"
				if s := idekit.Str(v["value"]); s != "" {
					return s
				}
			}
		}
		return ""
	}
	a := sessionAuth{
		SessionToken: pick("devin_session_token", "devinSessionToken", "sessionToken"),
		Auth1Token:   pick("devin_auth1_token", "devinAuth1Token", "auth1Token"),
		AccountID:    pick("devin_account_id", "devinAccountId", "accountID", "accountId"),
		PrimaryOrgID: pick("devin_primary_org_id", "devinPrimaryOrgId", "primaryOrgID", "primaryOrgId"),
	}
	if a.SessionToken == "" || a.Auth1Token == "" || a.AccountID == "" || a.PrimaryOrgID == "" {
		return a, fmt.Errorf("session bundle needs devin_session_token, devin_auth1_token, devin_account_id, devin_primary_org_id")
	}
	return a, nil
}

type planStatus struct {
	PlanName      string
	PlanEnd       time.Time
	DailyRemain   *float64
	WeeklyRemain  *float64
	DailyResetAt  time.Time
	WeeklyResetAt time.Time
}

func encodeRequest(token string) []byte {
	b := idekit.ProtoAppendBytes(nil, 1, []byte(token))
	return idekit.ProtoAppendVarint(b, 2, 1)
}

func decodeTimestamp(b []byte) time.Time {
	fs, err := idekit.ProtoDecode(b)
	if err != nil {
		return time.Time{}
	}
	var sec, nanos int64
	for _, f := range fs {
		if f.Wire == 0 && f.Num == 1 {
			sec = int64(f.Varint)
		} else if f.Wire == 0 && f.Num == 2 {
			nanos = int64(f.Varint)
		}
	}
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, nanos).UTC()
}

// decodePlanStatus parses GetPlanStatusResponse { 1: PlanStatus }.
func decodePlanStatus(data []byte) (*planStatus, error) {
	top, err := idekit.ProtoDecode(data)
	if err != nil {
		return nil, err
	}
	st := &planStatus{}
	found := false
	for _, f := range top {
		if f.Num != 1 || f.Wire != 2 {
			continue
		}
		found = true
		fs, err := idekit.ProtoDecode(f.Bytes)
		if err != nil {
			return nil, err
		}
		for _, g := range fs {
			switch {
			case g.Num == 1 && g.Wire == 2:
				if info, err := idekit.ProtoDecode(g.Bytes); err == nil {
					for _, h := range info {
						if h.Num == 2 && h.Wire == 2 {
							st.PlanName = string(h.Bytes)
						}
					}
				}
			case g.Num == 3 && g.Wire == 2:
				st.PlanEnd = decodeTimestamp(g.Bytes)
			case g.Num == 14 && g.Wire == 0:
				v := float64(g.Varint)
				st.DailyRemain = &v
			case g.Num == 15 && g.Wire == 0:
				v := float64(g.Varint)
				st.WeeklyRemain = &v
			case g.Num == 17 && g.Wire == 0:
				st.DailyResetAt = time.Unix(int64(g.Varint), 0).UTC()
			case g.Num == 18 && g.Wire == 0:
				st.WeeklyResetAt = time.Unix(int64(g.Varint), 0).UTC()
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("GetPlanStatus response missing plan_status")
	}
	return st, nil
}

func fetchPlanStatus(ctx context.Context, env *core.Env, a sessionAuth) (*planStatus, error) {
	resp, err := idekit.DoOK(ctx, env, idekit.Request{
		Method: "POST",
		URL:    planStatusURL,
		Header: map[string]string{
			"Content-Type":             "application/proto",
			"Connect-Protocol-Version": "1",
			"Origin":                   "https://windsurf.com",
			"Referer":                  "https://windsurf.com/profile",
			"x-auth-token":             a.SessionToken,
			"x-devin-session-token":    a.SessionToken,
			"x-devin-auth1-token":      a.Auth1Token,
			"x-devin-account-id":       a.AccountID,
			"x-devin-primary-org-id":   a.PrimaryOrgID,
		},
		Body: encodeRequest(a.SessionToken),
	})
	if err != nil {
		return nil, err
	}
	return decodePlanStatus(resp.Body)
}

func (st *planStatus) result(accountID string) *core.Result {
	b := idekit.NewBuilder(id).Account(accountID, "", st.PlanName, billing(st.PlanName), price(st.PlanName))
	if st.DailyRemain != nil {
		b.Pct("daily", "Daily quota", 100-*st.DailyRemain, idekit.TimePtr(st.DailyResetAt))
	}
	if st.WeeklyRemain != nil {
		b.Pct("weekly", "Weekly quota", 100-*st.WeeklyRemain, idekit.TimePtr(st.WeeklyResetAt))
	}
	return b.Result()
}

/* ───────── local cache ───────── */

type cachedPlanInfo struct {
	PlanName       string `json:"planName"`
	StartTimestamp int64  `json:"startTimestamp"`
	EndTimestamp   int64  `json:"endTimestamp"`
	Usage          *struct {
		Messages             *float64 `json:"messages"`
		UsedMessages         *float64 `json:"usedMessages"`
		RemainingMessages    *float64 `json:"remainingMessages"`
		FlowActions          *float64 `json:"flowActions"`
		UsedFlowActions      *float64 `json:"usedFlowActions"`
		RemainingFlowActions *float64 `json:"remainingFlowActions"`
		FlexCredits          *float64 `json:"flexCredits"`
		UsedFlexCredits      *float64 `json:"usedFlexCredits"`
	} `json:"usage"`
	QuotaUsage *struct {
		DailyRemainingPercent  *float64 `json:"dailyRemainingPercent"`
		WeeklyRemainingPercent *float64 `json:"weeklyRemainingPercent"`
		DailyResetAtUnix       int64    `json:"dailyResetAtUnix"`
		WeeklyResetAtUnix      int64    `json:"weeklyResetAtUnix"`
	} `json:"quotaUsage"`
}

func readLocal(env *core.Env) (*cachedPlanInfo, error) {
	vals, err := idekit.ReadItemTable(dbPath(env), "windsurf.settings.cachedPlanInfo")
	if err != nil {
		return nil, fmt.Errorf("Windsurf state DB unavailable: %w", err)
	}
	raw := vals["windsurf.settings.cachedPlanInfo"]
	if raw == "" {
		return nil, fmt.Errorf("no cached plan info (sign in to Windsurf): %w", idekit.ErrNoCredential)
	}
	return parseCachedPlanInfo([]byte(raw))
}

func parseCachedPlanInfo(data []byte) (*cachedPlanInfo, error) {
	var info cachedPlanInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return nil, fmt.Errorf("cached plan info: %w", err)
	}
	return &info, nil
}

func unixP(s int64) *time.Time {
	if s <= 0 {
		return nil
	}
	return idekit.TimePtr(idekit.UnixTime(float64(s)))
}

func countWindow(b *idekit.Builder, window, label string, used, remaining, total *float64, reset *time.Time) bool {
	if total == nil || *total <= 0 {
		return false
	}
	var u float64
	switch {
	case used != nil:
		u = *used
	case remaining != nil:
		u = math.Max(0, *total-*remaining)
	default:
		return false
	}
	b.Amount(window, label, "requests", math.Min(math.Max(u, 0), *total), *total, reset)
	return true
}

func (info *cachedPlanInfo) result() *core.Result {
	b := idekit.NewBuilder(id).Account("", "", info.PlanName, billing(info.PlanName), price(info.PlanName))
	haveDaily, haveWeekly := false, false
	if q := info.QuotaUsage; q != nil {
		if q.DailyRemainingPercent != nil {
			b.Pct("daily", "Daily quota", 100-*q.DailyRemainingPercent, unixP(q.DailyResetAtUnix))
			haveDaily = true
		}
		if q.WeeklyRemainingPercent != nil {
			b.Pct("weekly", "Weekly quota", 100-*q.WeeklyRemainingPercent, unixP(q.WeeklyResetAtUnix))
			haveWeekly = true
		}
	}
	if u := info.Usage; u != nil {
		if !haveDaily {
			countWindow(b, "messages", "Prompt credits", u.UsedMessages, u.RemainingMessages, u.Messages, unixP(info.EndTimestamp))
		}
		if !haveWeekly {
			countWindow(b, "flow_actions", "Flow action credits", u.UsedFlowActions, u.RemainingFlowActions, u.FlowActions, unixP(info.EndTimestamp))
		}
	}
	return b.Result()
}
