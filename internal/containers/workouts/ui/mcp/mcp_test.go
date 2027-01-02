package mcp

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/DevWolk/garminctl/internal/containers/workouts"
)

// The muscle filter's schema text names the muscles; it must follow the
// catalog when a refresh adds or drops one.
func TestMuscleSchemaListsTheCatalogMuscles(t *testing.T) {
	t.Parallel()

	exercises, err := workouts.FindExercisesAction{}.Run(workouts.ExerciseQuery{})
	if err != nil {
		t.Fatal(err)
	}

	var muscles []string
	for _, e := range exercises {
		muscles = append(muscles, workouts.MuscleNames(e.Muscles)...)
	}

	slices.Sort(muscles)
	muscles = slices.Compact(muscles)

	field, ok := reflect.TypeFor[exercisesIn]().FieldByName("Muscle")
	if !ok {
		t.Fatal("exercisesIn has no Muscle field")
	}

	_, list, found := strings.Cut(field.Tag.Get("jsonschema"), ": ")
	if !found {
		t.Fatalf("schema text has no muscle list: %q", field.Tag.Get("jsonschema"))
	}

	got := strings.Split(strings.ReplaceAll(list, " or ", ", "), ", ")
	if !reflect.DeepEqual(got, muscles) {
		t.Fatalf("schema lists %v, the catalog has %v", got, muscles)
	}
}
