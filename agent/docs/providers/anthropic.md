# Anthropic providers (claude, claudeplatform)

| Provider id | Name | Data source | Kind | User setup | Status |
|---|---|---|---|---|---|
| `claude` | Claude Code | JSONL transcripts in `~/.claude/projects`, `~/.config/claude/projects`, `$CLAUDE_CONFIG_DIR`, Claude Desktop agent/code sessions, claude-swap profiles; account from `~/.claude.json`; plan limits from `GET https://api.anthropic.com/api/oauth/usage` | `local_logs`, `local_auth` | Usage: nothing. Limits: Linux reads `~/.claude/.credentials.json` automatically; macOS keeps the token in the Keychain, so run `tally providers set claude keychain=1` (then click "Always Allow" on the one-time prompt) or run `tally sync` interactively | implemented |
| `claudeplatform` | Claude Platform (Anthropic API) | Admin API `usage_report/messages`, `cost_report`, `organizations/me` (daily) | `api_key` | `tally keys set claudeplatform` or `ANTHROPIC_ADMIN_KEY` (an `sk-ant-admin…` org admin key) | implemented (daily granularity) |
