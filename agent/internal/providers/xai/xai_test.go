package xai

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/apikit/apitest"
)

func p() core.Provider { pr, _ := core.Get(id); return pr }

// Shapes from CodexBar Resources/Plugins/xai.js.
func TestBalanceAndDailySpend(t *testing.T) {
	d := time.Now().UTC().AddDate(0, 0, -1).Truncate(24 * time.Hour).Format(time.RFC3339)
	s := apitest.NewServer(t, map[string]http.HandlerFunc{
		"/v1/billing/teams/team-123/prepaid/balance":          apitest.JSON(`{"total":{"val":"-2500"}}`),
		"/v1/billing/teams/team-123/postpaid/invoice/preview": apitest.JSON(`{"coreInvoice":{"amountAfterVat":"300"}}`),
		"POST /v1/billing/teams/team-123/usage": apitest.JSON(`{"timeSeries":[{"dataPoints":[
			{"timestamp":"` + d + `","values":[1.25]}]}],"limitReached":false}`),
	})
	res := apitest.Collect(t, p(), s.Env("xai-mgmt-key-123456", map[string]string{"team_id": "team-123"}))
	c := apitest.Limit(res, "credits")
	if c == nil || apitest.Val(c.Limit) != 25 || !strings.Contains(c.Label, "$22.00") {
		t.Fatalf("credits = %+v", c)
	}
	if len(res.Events) != 1 || res.Events[0].CostUSD != 1.25 || res.Events[0].Source != core.SourceBillingAPI {
		t.Fatalf("events = %+v", res.Events)
	}
	body := s.Seen("/v1/billing/teams/team-123/usage")[0].Body
	if !strings.Contains(body, "TIME_UNIT_DAY") || !strings.Contains(body, `"timezone":"Etc/GMT"`) {
		t.Fatalf("usage body = %s", body)
	}
}

func TestMissingTeam(t *testing.T) {
	s := apitest.NewServer(t, nil)
	if _, err := p().Collect(t.Context(), s.Env("xai-key-123456789", nil)); err == nil || !strings.Contains(err.Error(), "team") {
		t.Fatalf("err = %v", err)
	}
}

func TestRejectedKey(t *testing.T) {
	s := apitest.NewServer(t, map[string]http.HandlerFunc{"/v1/billing/teams/t/prepaid/balance": apitest.Status(403, `{}`)})
	if _, err := p().Collect(t.Context(), s.Env("xai-key-123456789", map[string]string{"team_id": "t"})); err == nil {
		t.Fatal("expected error")
	}
}
