// Package standard registers all built-in nsd-dns-panel modules via side-effect imports.
package standard

import (
	_ "github.com/zmide/nsd-dns-panel/modules/adapters/yaml"
	_ "github.com/zmide/nsd-dns-panel/modules/auth/basic"
	_ "github.com/zmide/nsd-dns-panel/modules/auth/header"
	_ "github.com/zmide/nsd-dns-panel/modules/auth/noop"
	_ "github.com/zmide/nsd-dns-panel/modules/auth/token"
	_ "github.com/zmide/nsd-dns-panel/modules/hooks/audit"
	_ "github.com/zmide/nsd-dns-panel/modules/hooks/webhook"
	_ "github.com/zmide/nsd-dns-panel/modules/management"
	_ "github.com/zmide/nsd-dns-panel/modules/secrets/env"
	_ "github.com/zmide/nsd-dns-panel/modules/secrets/ephemeral"
	_ "github.com/zmide/nsd-dns-panel/modules/secrets/file"
	_ "github.com/zmide/nsd-dns-panel/modules/state/memory"
	_ "github.com/zmide/nsd-dns-panel/modules/state/sqlite"
	_ "github.com/zmide/nsd-dns-panel/modules/sync/primary"
	_ "github.com/zmide/nsd-dns-panel/modules/sync/zonefile"
	_ "github.com/zmide/nsd-dns-panel/modules/webui"
)
