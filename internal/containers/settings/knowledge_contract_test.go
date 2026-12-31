package settings

import (
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestEmbeddedKnowledgeBytesUnchanged(t *testing.T) {
	t.Parallel()

	testdump.CheckDigest(t, deviceSettingsKnowledge, "545cb7297f26c27a20b0cfdfeabe42b189e310dabceb333043a7b745de4b61cf")
}
