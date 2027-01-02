package connect

import "github.com/DevWolk/garminctl/internal/ship/fit"

// FIT values of a TrueUp check_back file.
const (
	checkBackFileType = 39
	checkBackMesg     = 197
)

// isCheckBack reports a FIT file of type 39 holding message 197: Connect's
// TrueUp request to align several devices, which garminctl does not write.
func isCheckBack(data []byte) bool {
	if !fit.HasHeader(data) {
		return false
	}

	f, err := fit.Decode(data)
	if err != nil {
		return false
	}

	typed, found := false, false

	for _, m := range f.Messages() {
		switch m.Def.GlobalNum {
		case 0:
			v, ok := m.Value(0).(uint64)
			typed = ok && v == checkBackFileType
		case checkBackMesg:
			found = true
		}
	}

	return typed && found
}
