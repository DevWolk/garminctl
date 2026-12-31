package settings

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
)

//go:embed knowledge/device_settings.json
var deviceSettingsKnowledge []byte

// Note is a hand-maintained note about an undocumented message or field.
type Note struct {
	Name       string `json:"name,omitempty"`
	Note       string `json:"note,omitempty"`
	Confidence string `json:"confidence,omitempty"`
	// Values name the raw numbers of the field.
	Values map[string]string `json:"values,omitempty"`
}

// elements returns the elements of an array, or a single value as one.
func elements(raw any) []any {
	if array, ok := raw.([]any); ok {
		return array
	}

	return []any{raw}
}

// meaning names a raw value, or each element of an array. It is empty when no
// element has a name.
func (n Note) meaning(raw any) string {
	var names []string

	known := false

	for _, e := range elements(raw) {
		if e == nil {
			continue // an unused element
		}

		name, ok := n.Values[fmt.Sprint(e)]
		if !ok {
			name = fmt.Sprint(e)
		}

		known = known || ok

		names = append(names, name)
	}

	if !known {
		return ""
	}

	return strings.Join(names, ", ")
}

// options returns the names of Values in the order of their numbers.
func (n Note) options() []string {
	raws := slices.SortedFunc(maps.Keys(n.Values), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	})

	names := make([]string, len(raws))
	for i, raw := range raws {
		names[i] = n.Values[raw]
	}

	return names
}

// number returns the raw number a name of Values stands for.
func (n Note) number(name string) (int64, bool) {
	for raw, value := range n.Values {
		if strings.EqualFold(value, name) {
			num, err := strconv.ParseInt(raw, 10, 64)
			return num, err == nil
		}
	}

	return 0, false
}

// Knowledge holds notes keyed by "<mesg>" and "<mesg>.<field>".
type Knowledge struct {
	Messages       map[string]Note `json:"messages"`
	Fields         map[string]Note `json:"fields"`
	ConnectManaged []string        `json:"connectManaged"`
	managed        map[string]bool
}

// field returns the note about a field; its zero value when there is none.
func (k *Knowledge) field(mesg uint16, num uint8) Note {
	return k.Fields[strconv.Itoa(int(mesg))+"."+strconv.Itoa(int(num))]
}

// ManagedByConnect reports whether the field is in the Connect-managed set.
func (k *Knowledge) ManagedByConnect(mesg uint16, field uint8) bool {
	key := fmt.Sprintf("%d.%d", mesg, field)
	if k.managed != nil {
		return k.managed[key]
	}

	// Caller-created or decoded snapshots have no index. Lookups stay pure;
	// deriving a map here would race when the same snapshot is read concurrently.
	return slices.Contains(k.ConnectManaged, key)
}

var (
	knowledgeOnce sync.Once
	knowledgeVal  *Knowledge
)

// DefaultKnowledge returns an independent snapshot of the embedded notes.
func DefaultKnowledge() *Knowledge {
	return defaultKnowledge().snapshot()
}

func defaultKnowledge() *Knowledge {
	knowledgeOnce.Do(func() {
		var k Knowledge
		if err := json.Unmarshal(deviceSettingsKnowledge, &k); err != nil {
			panic("knowledge/device_settings.json: " + err.Error())
		}

		k.managed = make(map[string]bool, len(k.ConnectManaged))
		for _, key := range k.ConnectManaged {
			k.managed[key] = true
		}

		knowledgeVal = &k
	})

	return knowledgeVal
}

func (k *Knowledge) snapshot() *Knowledge {
	fields := maps.Clone(k.Fields)
	for key, note := range fields {
		note.Values = maps.Clone(note.Values)
		fields[key] = note
	}

	return &Knowledge{
		Messages: maps.Clone(k.Messages), Fields: fields,
		ConnectManaged: slices.Clone(k.ConnectManaged),
	}
}
