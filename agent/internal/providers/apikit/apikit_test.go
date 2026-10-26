package apikit

import (
	"strings"
	"testing"
	"time"

	"github.com/arnavprabhu/tally/agent/internal/core"
)

func TestParseMoneyAndNum(t *testing.T) {
	for in, want := range map[string]float64{"$1,234.50": 1234.5, "¥12": 12, " 3 ": 3, "12.5%": 12.5, "8.50E-8": 8.5e-8} {
		if got, ok := ParseMoney(in); !ok || got != want {
			t.Errorf("ParseMoney(%q) = %v,%v", in, got, ok)
		}
	}
	if _, ok := ParseMoney("abc"); ok {
		t.Error("abc parsed")
	}
	if _, ok := Num(true); ok {
		t.Error("bool parsed as number")
	}
}

func TestToUSD(t *testing.T) {
	if v, ok := ToUSD(100, "cny"); !ok || v < 13.999 || v > 14.001 {
		t.Fatalf("CNY = %v", v)
	}
	if _, ok := ToUSD(1, "XYZ"); ok {
		t.Fatal("unknown currency converted")
	}
	if Money(12.3, "CNY") != "¥12.30 CNY" || Money(1, "") != "$1.00" {
		t.Fatal("Money format")
	}
}

func TestNormalizeCookie(t *testing.T) {
	if got := NormalizeCookie("Cookie: a=1;  b = 2 ; junk"); got != "a=1; b=2" {
		t.Fatalf("header = %q", got)
	}
	curl := `curl 'https://x.test/api' -H 'accept: */*' -H 'cookie: sid=abc; csrftoken=t' --compressed`
	if got := NormalizeCookie(curl); got != "sid=abc; csrftoken=t" {
		t.Fatalf("curl = %q", got)
	}
	if CookieValue("a=1; B=2", "b") != "2" {
		t.Fatal("CookieValue")
	}
}

func TestJWTClaims(t *testing.T) {
	tok := "eyJhbGciOiJub25lIn0.eyJleHAiOjE3MDAwMDAwMDAsInN1YiI6InUxIn0.sig"
	c := JWTClaims(tok)
	if c == nil || Str(c["sub"]) != "u1" || F(c["exp"]) != 1700000000 {
		t.Fatalf("claims = %v", c)
	}
	if JWTClaims("not-a-jwt") != nil {
		t.Fatal("garbage decoded")
	}
}

func TestFindHelpersAndEmbedded(t *testing.T) {
	v, _ := ParseAny([]byte(`{"a":{"payload":"{\"x\":{\"per5HourTotalQuota\":10}}"},"b":[{"code":"0"}]}`))
	e := ExpandEmbeddedJSON(v)
	if FindObjWithAny(e, "per5HourTotalQuota") == nil {
		t.Fatal("embedded JSON not expanded")
	}
	if Str(FindKey(e, IsStr, "code")) != "0" {
		t.Fatal("FindKey")
	}
	if FoldGet(map[string]any{"Used_Percent": 3}, "usedpercent") != 3 {
		t.Fatal("FoldGet")
	}
}

func TestResultBuilder(t *testing.T) {
	r := NewResult("x", &core.Env{Now: time.Date(2026, 10, 26, 15, 30, 0, 0, time.UTC)})
	r.SetKeyAccount("sk-secret-abcd1234", "Pro", core.BillingAPI)
	r.Window("session", "5-hour", 25, 100, "requests", nil)
	r.Balance("credits", "Balance", 5, "usd")
	r.Event("m", r.Now(), core.Tokens{Input: 1}, 1, 0.5, core.SourceBillingAPI)
	r.Event("m", r.Now().Add(10*time.Minute), core.Tokens{Input: 2}, 1, 0.25, core.SourceBillingAPI)
	res := r.Done()
	if len(res.Events) != 1 || res.Events[0].Tokens.Input != 3 || res.Events[0].CostUSD != 0.75 || res.Events[0].Time.Minute() != 0 || !res.Replace {
		t.Fatalf("events = %+v", res.Events)
	}
	a := res.Accounts[0]
	if a.Label != "key …1234" || strings.Contains(a.AccountKey, "secret") || len(a.AccountKey) != 16 {
		t.Fatalf("account = %+v", a)
	}
	if *res.Limits[0].UsedPercent != 25 || res.Limits[0].AccountKey != a.AccountKey || res.Limits[1].Used != nil {
		t.Fatalf("limits = %+v", res.Limits)
	}
}

func TestWindowNames(t *testing.T) {
	cases := map[int]string{300: "session", 1440: "daily", 10080: "weekly", 43200: "monthly", 240: "4h", 0: ""}
	for m, want := range cases {
		if got := WindowName(m); got != want {
			t.Errorf("WindowName(%d) = %q", m, got)
		}
	}
}
