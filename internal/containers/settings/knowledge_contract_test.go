package settings

import (
	"testing"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/testdump"
)

func TestKnowledgeViewsAreIndependent(t *testing.T) {
	t.Parallel()

	sess, _ := actionFixture(t)

	want := knowledgeJSON(t, DefaultKnowledge())
	accessor := DefaultKnowledge()
	accessor.Fields["2.3"].Values["0"] = "accessor change"
	clear(accessor.Fields)
	clear(accessor.Messages)
	accessor.ConnectManaged[0] = "accessor change"

	view, err := loadSettingsTask(t.Context(), sess, fit.MustProfile())
	if err != nil {
		t.Fatal(err)
	}

	if knowledgeJSON(t, view.Knowledge) != want {
		t.Fatal("accessor mutation changed the settings view")
	}

	clear(view.Knowledge.Fields)
	clear(view.Knowledge.Messages)
	view.Knowledge.ConnectManaged[0] = "view change"

	next, err := loadSettingsTask(t.Context(), sess, fit.MustProfile())
	if err != nil {
		t.Fatal(err)
	}

	if knowledgeJSON(t, next.Knowledge) != want || knowledgeJSON(t, DefaultKnowledge()) != want {
		t.Fatal("a settings view modified published knowledge")
	}
}

func TestEmbeddedKnowledgeBytesUnchanged(t *testing.T) {
	t.Parallel()

	testdump.CheckDigest(t, deviceSettingsKnowledge, "685b58905b1d66f147b132d21be36df6f62fb00d53a46477c13df971298538a5")
}
