package ptp

import "testing"

// The watch and the cable decide what arrives here.
func FuzzParseObject(f *testing.F) {
	for _, name := range []string{"Activity", "\u0442\u0440\u0435\u043a \U0001f3b5.fit", ""} {
		data, err := encodeObject(1, 2, name, 3, name == "Activity")
		if err != nil {
			f.Fatal(err)
		}

		f.Add(data)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		object, err := parseObject(7, data)
		if err != nil || !ValidName(object.Name) || len(object.Name) > maxNameUnits {
			return
		}

		sent, err := encodeObject(1, 2, object.Name, int(object.Size), object.Dir)
		if err != nil {
			t.Fatalf("%q cannot be sent back: %v", object.Name, err)
		}

		if again, err := parseObject(7, sent); err != nil || again != object {
			t.Fatalf("sent %+v, read %+v, %v", object, again, err)
		}
	})
}

func FuzzParseHandles(f *testing.F) {
	f.Add(numbers(7, 8))

	f.Fuzz(func(t *testing.T, data []byte) {
		if handles, err := ParseHandles(data); err == nil && 4+4*len(handles) > len(data) {
			t.Fatalf("%d numbers out of %d bytes", len(handles), len(data))
		}
	})
}
