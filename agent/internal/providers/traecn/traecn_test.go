package traecn

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/arnavprabhu/tally/agent/internal/providers/idekit"
)

func TestTraeCN(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cloudide/api/v3/common/GetUserToken":
			io.WriteString(w, `{"Result":{"Token":"jwt1"}}`)
		case "/trae/api/v2/pay/user_current_entitlement_list":
			if r.Header.Get("Authorization") != "Cloud-IDE-JWT jwt1" {
				w.WriteHeader(401)
				return
			}
			io.WriteString(w, `{"is_credits_billing":true,"usage_summary":{"total_amount":600,"consumed_amount":150},"user_entitlement_pack_list":[{"group_type":0,"status":1,"display_desc":"Pro"}]}`)
		}
	}))
	defer srv.Close()
	apiBase = srv.URL
	res, err := collect(context.Background(), idekit.TestEnv(t.TempDir(), srv.Client(), "sid=1"))
	if err != nil {
		t.Fatal(err)
	}
	if res.Accounts[0].PlanName != "Pro" || *res.Limits[0].UsedPercent != 25 {
		t.Fatalf("%+v", res)
	}
}
