package qwencloud

import (
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Envelope shapes from CodexBar Resources/Plugins/qwencloud-team.js.
func TestTeamCredits(t *testing.T) {
	now := time.Now()
	start := strconv.FormatInt(now.Add(-24*time.Hour).UnixMilli(), 10)
	end := strconv.FormatInt(now.Add(24*time.Hour).UnixMilli(), 10)
	flush := strconv.FormatInt(now.Add(6*time.Hour).UnixMilli(), 10)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/tool/user/info.json": apitest.JSON(`{"code":"200","data":{"secToken":"sec-abc"}}`),
		"POST /data/api.json": func(w http.ResponseWriter, r *http.Request) {
			r.ParseForm()
			switch r.Form.Get("action") {
			case "LoadHumanInfo":
				apitest.JSON(`{"successResponse":true,"data":{"Data":{"SellerInfoDto":{"Nbid":"nb-1"}}}}`)(w, r)
			case "GetSeatSubscriptionSummary":
				if r.Form.Get("sec_token") != "sec-abc" || !strings.Contains(r.Form.Get("params"), `"Nbid":"nb-1"`) {
					http.Error(w, "bad", 400)
					return
				}
				apitest.JSON(`{"successResponse":true,"data":{"Data":{"StartTime":`+start+`,"EndTime":`+end+`,
					"ProductCode":"sfm_tokenplanteams_dp_intl","SubscriptionGroupList":[{"SpecType":"pro","NextCycleFlushTime":`+flush+`,
					"EquityList":[{"EquityCode":"credit_value","TotalValue":"1000","SurplusValue":"750"},{"EquityCode":"seat"}]}]}}}`)(w, r)
			}
		},
	})
	res := apitest.Collect(t, p(), s.Env("login_aliyunid_ticket=abc; cna=xyz", nil))
	l := apitest.Limit(res, "team_credits")
	if l == nil || apitest.Val(l.UsedPercent) != 25 || l.ResetsAt == nil {
		t.Fatalf("team = %+v", l)
	}
	if res.Accounts[0].PlanName != "Pro Team" {
		t.Fatalf("account = %+v", res.Accounts[0])
	}
}

func TestLoginRequired(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/tool/user/info.json": apitest.JSON(`{"code":"ConsoleNeedLogin"}`)})
	if _, err := p().Collect(t.Context(), s.Env("a=b", nil)); err == nil || !strings.Contains(err.Error(), "login") {
		t.Fatalf("err = %v", err)
	}
}
