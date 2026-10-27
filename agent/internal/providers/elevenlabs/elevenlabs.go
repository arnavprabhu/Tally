// Package elevenlabs ports CodexBar's ElevenLabs plugin: GET /v1/user/subscription.
package elevenlabs

import (
	"context"
	"strings"

	"github.com/arnavprabhu/tally/agent/internal/core"
	"github.com/arnavprabhu/tally/agent/internal/providers/gatewaykit"
)

const defaultBase = "https://api.elevenlabs.io"

// Provider is the registered ElevenLabs provider.
var Provider = &gatewaykit.Provider{
	Meta: core.Info{
		ID: "elevenlabs", Name: "ElevenLabs", Kinds: gatewaykit.APIKeyKinds,
		EnvKeys: []string{"ELEVENLABS_API_KEY", "XI_API_KEY"}, DefaultOn: true,
		Description: "ElevenLabs subscription character credits and voice slots",
		Docs:        "ElevenLabs /v1/user/subscription; key needs user_read (`tally keys set elevenlabs` or ELEVENLABS_API_KEY / XI_API_KEY; ELEVENLABS_API_URL overrides host)",
	},
	Fetch: fetch,
}

func init() { gatewaykit.Register(Provider) }

type subscription struct {
	Tier                        string          `json:"tier"`
	Status                      string          `json:"status"`
	CharacterCount              *gatewaykit.Num `json:"character_count"`
	CharacterLimit              *gatewaykit.Num `json:"character_limit"`
	NextCharacterCountResetUnix *gatewaykit.Num `json:"next_character_count_reset_unix"`
	VoiceSlotsUsed              *gatewaykit.Num `json:"voice_slots_used"`
	VoiceLimit                  *gatewaykit.Num `json:"voice_limit"`
	ProfessionalVoiceSlotsUsed  *gatewaykit.Num `json:"professional_voice_slots_used"`
	ProfessionalVoiceLimit      *gatewaykit.Num `json:"professional_voice_limit"`
}

func fetch(ctx context.Context, env *core.Env, r *gatewaykit.Result) error {
	key, err := gatewaykit.RequireKey(env, "elevenlabs")
	if err != nil {
		return err
	}
	base, err := gatewaykit.BaseURL(env, defaultBase, "ELEVENLABS_API_URL")
	if err != nil {
		return err
	}
	base = strings.TrimSuffix(base, "/v1")
	c := gatewaykit.NewClient(env, "ElevenLabs", map[string]string{"xi-api-key": key})
	var s subscription
	if err := c.GetJSON(ctx, base+"/v1/user/subscription", nil, &s); err != nil {
		return err
	}
	plan := gatewaykit.TitleCase(s.Tier)
	if s.Status != "" && !strings.EqualFold(s.Status, "active") && plan != "" {
		plan += " · " + s.Status
	}
	billing := core.BillingSubscription
	if strings.EqualFold(s.Tier, "free") {
		billing = core.BillingFree
	}
	r.SetKeyAccount(key, plan, billing)
	if s.CharacterCount != nil && s.CharacterLimit != nil {
		resets := s.NextCharacterCountResetUnix
		l := core.Limit{Window: "monthly", Label: "Character credits", Used: core.F64(s.CharacterCount.F()),
			Limit: core.F64(s.CharacterLimit.F()), Unit: "credits", UsedPercent: core.F64(0)}
		if s.CharacterLimit.F() > 0 {
			l.UsedPercent = core.F64(s.CharacterCount.F() / s.CharacterLimit.F() * 100)
		}
		if resets != nil && resets.F() > 0 {
			l.ResetsAt = gatewaykit.TimePtr(gatewaykit.UnixTime(resets.F()))
		}
		r.AddLimit(l)
	}
	if s.VoiceSlotsUsed != nil && s.VoiceLimit != nil && s.VoiceLimit.F() > 0 {
		r.Window("voice_slots", "Voice slots", s.VoiceSlotsUsed.F(), s.VoiceLimit.F(), "slots", nil)
	}
	if s.ProfessionalVoiceSlotsUsed != nil && s.ProfessionalVoiceLimit != nil && s.ProfessionalVoiceLimit.F() > 0 {
		r.Window("professional_voices", "Professional voices", s.ProfessionalVoiceSlotsUsed.F(), s.ProfessionalVoiceLimit.F(), "slots", nil)
	}
	return nil
}
