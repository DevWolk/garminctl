package workouts

import (
	"cmp"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/DevWolk/garminctl/internal/ship/fit"
	"github.com/DevWolk/garminctl/internal/ship/refusal"
)

// exerciseKnowledge holds Garmin Connect's exercise lists, English titles and
// muscles, written by tools/exercisecatalog.
//
//go:embed knowledge/exercises.json
var exerciseKnowledge []byte

// Exercise is a Garmin exercise a workout step can name. The watch titles the
// step with it and, on a model with muscle maps, shows the muscles it works.
type Exercise struct {
	ID               string   `json:"id"`                         // CATEGORY/NAME, the value of a step's exercise
	Title            string   `json:"title,omitempty"`            // Garmin Connect's English name
	Catalogs         []string `json:"catalogs"`                   // the Garmin Connect lists that hold it
	Muscles          []string `json:"muscles,omitempty"`          // the primary muscles Garmin Connect lists for it
	SecondaryMuscles []string `json:"secondaryMuscles,omitempty"` // the secondary ones

	category, name       string
	fitCategory, fitName uint16
	// categoryWords and nameWords are the search words of the id's two parts;
	// nameWords also holds the title's.
	categoryWords, nameWords []string
}

// exerciseCatalog indexes the embedded exercise lists.
type exerciseCatalog struct {
	byID    map[string]*Exercise
	byName  map[string][]*Exercise // one NAME may appear in several categories
	all     []*Exercise            // sorted by ID
	names   []string               // catalog names, sorted
	muscles []string               // primary muscle names, sorted
}

var loadExercises = sync.OnceValues(func() (*exerciseCatalog, error) {
	return parseExercises(exerciseKnowledge)
})

func parseExercises(data []byte) (*exerciseCatalog, error) {
	var k struct {
		Catalogs map[string]map[string][]string `json:"catalogs"`
		Titles   map[string]string              `json:"titles"`
		Muscles  map[string]string              `json:"muscles"` // "PRIMARY PRIMARY; SECONDARY"
	}

	if err := json.Unmarshal(data, &k); err != nil {
		return nil, fmt.Errorf("exercise catalog: %w", err)
	}

	p, err := fit.DefaultProfile()
	if err != nil {
		return nil, err
	}

	c := &exerciseCatalog{byID: map[string]*Exercise{}, byName: map[string][]*Exercise{}}

	for _, catalog := range slices.Sorted(maps.Keys(k.Catalogs)) {
		c.names = append(c.names, catalog)

		for category, names := range k.Catalogs[catalog] {
			for _, name := range names {
				if err := c.add(p, catalog, category, name); err != nil {
					return nil, err
				}
			}
		}
	}

	if len(c.all) == 0 {
		return nil, errors.New("exercise catalog is empty")
	}

	slices.SortFunc(c.all, func(a, b *Exercise) int { return cmp.Compare(a.ID, b.ID) })

	for _, e := range c.all {
		e.Title = k.Titles[e.ID]
		e.categoryWords = searchWords(e.category)
		e.nameWords = searchWords(e.name + " " + e.Title)

		primary, secondary, _ := strings.Cut(k.Muscles[e.ID], ";")
		e.Muscles, e.SecondaryMuscles = strings.Fields(primary), strings.Fields(secondary)

		for _, m := range e.Muscles {
			if !slices.Contains(c.muscles, m) {
				c.muscles = append(c.muscles, m)
			}
		}
	}

	slices.Sort(c.muscles)

	return c, nil
}

// add records one exercise of one catalog; catalogs arrive sorted, so each
// exercise lists its catalogs in order.
func (c *exerciseCatalog) add(p *fit.Profile, catalog, category, name string) error {
	id := category + "/" + name
	if e, ok := c.byID[id]; ok {
		if !slices.Contains(e.Catalogs, catalog) {
			e.Catalogs = append(e.Catalogs, catalog)
		}

		return nil
	}

	fitCategory, fitName, ok := p.Exercise(category, name)
	if !ok {
		return fmt.Errorf("exercise catalog: no FIT value for %s", id)
	}

	e := &Exercise{ID: id, Catalogs: []string{catalog}, category: category, name: name, fitCategory: fitCategory, fitName: fitName}
	c.byID[id] = e
	c.byName[name] = append(c.byName[name], e)
	c.all = append(c.all, e)

	return nil
}

// ExerciseQuery narrows FindExercisesAction; an empty field does not narrow.
type ExerciseQuery struct {
	Catalog string // one Garmin Connect list: strength, yoga, pilates or mobility
	Muscle  string // a primary muscle, such as glutes or lower back
	Words   string // words of the id or title
}

// FindExercisesAction looks exercises up in Garmin Connect's lists. It needs
// neither the watch nor the account.
type FindExercisesAction struct{}

// Run lists the exercises that match the query: every word in the id or
// title, the catalog and the primary muscle. A word of one or two characters
// must be a whole word of the id or title; a longer word may be part of one.
func (FindExercisesAction) Run(q ExerciseQuery) ([]Exercise, error) {
	c, err := loadExercises()
	if err != nil {
		return nil, err
	}

	catalog := strings.ToLower(strings.TrimSpace(q.Catalog))
	if catalog != "" && !slices.Contains(c.names, catalog) {
		return nil, refusal.Invalidf("unknown exercise catalog %q (%s)", catalog, strings.Join(c.names, ", "))
	}

	muscle := strings.Join(strings.Fields(strings.ToUpper(muscleSpaces.Replace(q.Muscle))), "_")
	if q.Muscle != "" && !slices.Contains(c.muscles, muscle) {
		return nil, refusal.Invalidf("unknown muscle %q (%s)", q.Muscle, strings.Join(MuscleNames(c.muscles), ", "))
	}

	words := searchWords(q.Words)
	out := []Exercise{}

	if len(words) == 0 && strings.TrimSpace(q.Words) != "" {
		return out, nil // a query without a letter or digit matches nothing
	}

	for _, e := range c.all {
		inCatalog := catalog == "" || slices.Contains(e.Catalogs, catalog)
		works := muscle == "" || slices.Contains(e.Muscles, muscle)

		if matched, _ := e.match(words); inCatalog && works && matched == len(words) {
			out = append(out, e.clone())
		}
	}

	return out, nil
}

// muscleSpaces turns the separators a muscle name may be written with into
// spaces.
var muscleSpaces = strings.NewReplacer("_", " ", "-", " ")

// Muscles lists the primary muscles FindExercisesAction can filter by, as
// MuscleNames writes them.
func Muscles() ([]string, error) {
	c, err := loadExercises()
	if err != nil {
		return nil, err
	}

	return MuscleNames(c.muscles), nil
}

// MuscleNames writes catalog muscle ids for people: LOWER_BACK is "lower
// back".
func MuscleNames(ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, strings.ToLower(strings.ReplaceAll(id, "_", " ")))
	}

	return out
}

func (e *Exercise) clone() Exercise {
	out := *e
	out.Catalogs = slices.Clone(e.Catalogs)
	out.Muscles, out.SecondaryMuscles = slices.Clone(e.Muscles), slices.Clone(e.SecondaryMuscles)
	out.categoryWords, out.nameWords = nil, nil

	return out
}

// match counts the query words the exercise holds and scores them: a word in
// the name or title counts twice as much as one found only in the category.
func (e *Exercise) match(words []string) (matched, score int) {
	for _, w := range words {
		switch {
		case hasWord(e.nameWords, w):
			matched++
			score += 2
		case hasWord(e.categoryWords, w):
			matched++
			score++
		}
	}

	return matched, score
}

// hasWord reports whether word is one of words or, when it has three or more
// characters, part of one.
func hasWord(words []string, word string) bool {
	if len([]rune(word)) < 3 {
		return slices.Contains(words, word)
	}

	return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(w, word) })
}

// resolveExercise finds the exercise a step names by its CATEGORY/NAME id.
// Case, spaces, hyphens and apostrophes do not matter. A name without its
// category is refused, because many names are unique only as a variant with
// equipment; the error lists the closest ids.
func resolveExercise(ref string) (*Exercise, error) {
	c, err := loadExercises()
	if err != nil {
		return nil, err
	}

	key := exerciseKey(ref)
	if e, ok := c.byID[key]; ok {
		return e, nil
	}

	if key != "" && !strings.Contains(key, "/") {
		return nil, fmt.Errorf("exercise %q needs its category, as CATEGORY/NAME%s", ref, c.similar(key, "; did you mean: "))
	}

	return nil, fmt.Errorf("unknown exercise %q%s", ref, c.similar(key, "; similar: "))
}

// stepExercise returns the exercise a validated step names, or nil.
func stepExercise(st StepSpec) *Exercise {
	if st.Exercise == "" {
		return nil
	}

	e, err := resolveExercise(st.Exercise)
	if err != nil {
		return nil
	}

	return e
}

// hasExercises reports whether any step of the workout names an exercise.
func hasExercises(steps []StepSpec) bool {
	for _, st := range steps {
		if st.Exercise != "" || hasExercises(st.Steps) {
			return true
		}
	}

	return false
}

// Exercises lists the distinct exercises the steps of a validated workout
// name, in step order.
func (w *WorkoutSpec) Exercises() []Exercise {
	out := []Exercise{}

	for _, f := range flattenSteps(w.Steps) {
		e := stepExercise(f.st)
		if f.repeatN > 0 || e == nil || slices.ContainsFunc(out, func(o Exercise) bool { return o.ID == e.ID }) {
			continue
		}

		out = append(out, e.clone())
	}

	return out
}

var apostrophes = strings.NewReplacer("'", "", "’", "")

// exerciseKey writes a reference the way the catalog spells ids:
// "pose / downward-facing dog" is POSE/DOWNWARD_FACING_DOG.
func exerciseKey(ref string) string {
	parts := strings.Split(strings.ToUpper(apostrophes.Replace(ref)), "/")
	for i, p := range parts {
		p = strings.Join(strings.Fields(strings.ReplaceAll(p, "-", " ")), "_")
		if p != "" && isDigitByte(p[0]) && (i > 0 || len(parts) == 1) {
			p = "_" + p // Garmin's spelling of a name that starts with a digit
		}

		parts[i] = p
	}

	return strings.Join(parts, "/")
}

func isDigitByte(c byte) bool { return c >= '0' && c <= '9' }

// maxSimilar bounds the ids an error message offers.
const maxSimilar = 5

// similar names up to maxSimilar exercises close to an unknown reference,
// best first: those whose name is the reference's last part, then those that
// share the most words with it. Each is written as ID (Title).
func (c *exerciseCatalog) similar(key, prefix string) string {
	words := searchWords(key)
	if len(words) == 0 {
		return ""
	}

	type scored struct {
		e     *Exercise
		score int
	}

	exact := c.byName[key[strings.LastIndex(key, "/")+1:]]

	var best []scored

	for _, e := range c.all {
		_, score := e.match(words)
		if slices.Contains(exact, e) {
			score += 2 * len(words) // above any exercise that only shares words
		}

		if score > 0 {
			best = append(best, scored{e: e, score: score})
		}
	}

	if len(best) == 0 {
		return ""
	}

	// c.all is sorted by id, so a stable sort keeps ids in order within a score.
	slices.SortStableFunc(best, func(a, b scored) int { return cmp.Compare(b.score, a.score) })

	found := make([]string, 0, maxSimilar)
	for _, s := range best[:min(maxSimilar, len(best))] {
		found = append(found, s.e.label())
	}

	return prefix + strings.Join(found, ", ")
}

// label writes the exercise for a message: its id and, when known, its title.
func (e *Exercise) label() string {
	if e.Title == "" {
		return e.ID
	}

	return e.ID + " (" + e.Title + ")"
}

// searchWords splits text into its distinct upper-case words: runs of letters
// and digits, with apostrophes dropped so "child's" is CHILDS.
func searchWords(text string) []string {
	words := strings.FieldsFunc(strings.ToUpper(apostrophes.Replace(text)), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	slices.Sort(words)

	return slices.Compact(words)
}
