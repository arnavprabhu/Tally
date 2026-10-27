// Package legal embeds the third-party license notices shipped with the binary.
// Regenerate THIRD_PARTY_NOTICES.txt with scripts/gen-notices.sh.
package legal

import _ "embed"

//go:embed THIRD_PARTY_NOTICES.txt
var ThirdPartyNotices string
