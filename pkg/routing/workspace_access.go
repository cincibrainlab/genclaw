package routing

import (
	"os"

	"github.com/sipeed/picoclaw/pkg/bus"
)

// Missing scope and invalid configuration must reach the agent's live check
// without first accessing local workspace files or interpreting queue controls.
func workspaceAccessProtected(msg bus.InboundMessage) bool {
	_, configured := os.LookupEnv("GENCLAW_ATOMICQMS_ACCESS_SOCKET")
	return configured || msg.WorkspaceIdentity != nil
}
