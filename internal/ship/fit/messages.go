package fit

import "math"

// ProfileVersion is the FIT profile of the files garminctl writes: 21.217.
const ProfileVersion = 21217

// Numbers of the messages garminctl itself reads or writes.
const (
	MesgFileID        = 0
	MesgSport         = 12
	MesgSession       = 18
	MesgLap           = 19
	MesgRecord        = 20
	MesgEvent         = 21
	MesgWorkout       = 26
	MesgWorkoutStep   = 27
	MesgCourse        = 31
	MesgCoursePoint   = 32
	MesgSoftware      = 35
	MesgFileCreator   = 49
	MesgMemoGlob      = 145
	MesgSet           = 225
	MesgExerciseTitle = 264

	// Garmin does not document these.
	MesgLocation       = 29  // a saved place
	MesgLocationsMode  = 189 // what the watch does with the places of a file
	MesgSettingsChange = 217 // one value of a settings-change file
)

// Fields of file_id, the message that says what a file is and who made it.
const (
	FileType         = 0
	FileManufacturer = 1
	FileProduct      = 2
	FileSerial       = 3
	FileCreated      = 4
	FileNumber       = 5
)

// Values of FileType. Garmin does not document the last two.
const (
	TypeWorkout        = 5
	TypeCourse         = 6
	TypeLocations      = 8
	TypeSettingsChange = 41
)

// Who made a file.
const (
	ManufacturerGarmin = 1
	ProductConnect     = 65534 // Garmin Connect, and garminctl after its example
)

// FileIDDefs is the layout of file_id with these of its fields, in this order.
func FileIDDefs(fields ...uint8) []FieldDef {
	layout := [...]FieldDef{
		FileType:         {Num: FileType, Size: 1, BaseType: BaseEnum},
		FileManufacturer: {Num: FileManufacturer, Size: 2, BaseType: BaseUint16},
		FileProduct:      {Num: FileProduct, Size: 2, BaseType: BaseUint16},
		FileSerial:       {Num: FileSerial, Size: 4, BaseType: BaseUint32z},
		FileCreated:      {Num: FileCreated, Size: 4, BaseType: BaseUint32},
		FileNumber:       {Num: FileNumber, Size: 2, BaseType: BaseUint16},
	}

	defs := make([]FieldDef, len(fields))
	for i, f := range fields {
		defs[i] = layout[f]
	}

	return defs
}

// Serial is the serial number of a watch in file_id, which holds the low 32 bits of
// its unit ID.
func Serial(unitID uint64) uint32 { return uint32(unitID & math.MaxUint32) }
