# Security

## Reporting a vulnerability

Please do not open a public issue. Report it privately through
[GitHub security advisories](https://github.com/arnavprabhu/Tally/security/advisories/new)
with what you found, how to reproduce it and which version or commit it affects. You will
get a reply there, and credit in the fix if you want it.

## What matters most

- The agent must never upload prompts, completions, source code, file paths, API keys,
  OAuth tokens or cookies. `tally sync --dry-run` prints exactly what would be sent.
- The agent must only install updates signed by a key compiled into it, and only talk to
  an `https` server (plain `http` is allowed for localhost).
- The server stores device tokens only as SHA-256 hashes.

## Running your own install

Tally is a single-user app with no sign-in: anyone who can reach the dashboard is the
owner. Keep it on a private network or put your own authentication in front of it.
