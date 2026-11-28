// Command exercisecatalog refreshes the exercises a workout step may name,
// internal/containers/workouts/knowledge/exercises.json, from Garmin
// Connect's public exercise lists and their English titles. It keeps the
// exercises the FIT profile can encode and lists the others on stderr. An
// exercise without a title, or a download cut off at the size limit, fails
// the run and leaves the file as it was.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/DevWolk/garminctl/internal/ship/fit"
)

const (
	baseURL    = "https://connect.garmin.com/web-data/exercises/"
	titlesURL  = "https://connect.garmin.com/web-translations/exercise_types/exercise_types.properties"
	userAgent  = "Mozilla/5.0"
	maxCatalog = 4 << 20
)

// catalogFiles maps each catalog name to Garmin Connect's file.
var catalogFiles = map[string]string{
	"strength": "Exercises.json",
	"yoga":     "Yoga.json",
	"pilates":  "Pilates.json",
	"mobility": "Mobility.json",
}

// knowledge is the file the workouts package embeds.
type knowledge struct {
	Source   string                         `json:"source"`
	Catalogs map[string]map[string][]string `json:"catalogs"`
	Titles   map[string]string              `json:"titles"`  // CATEGORY/NAME → English title
	Muscles  map[string]muscles             `json:"muscles"` // CATEGORY/NAME → the muscles it works
}

// muscles are the muscle groups Garmin Connect lists for an exercise. In the
// file they are one line, "PRIMARY PRIMARY; SECONDARY SECONDARY".
type muscles struct {
	Primary, Secondary []string
}

// MarshalJSON writes the muscles as one string.
func (m muscles) MarshalJSON() ([]byte, error) {
	line := strings.Join(m.Primary, " ")
	if len(m.Secondary) > 0 {
		line += "; " + strings.Join(m.Secondary, " ")
	}

	return json.Marshal(line)
}

// connectCatalog is the shape of one Garmin Connect exercise file.
type connectCatalog struct {
	Categories map[string]struct {
		Exercises map[string]struct {
			PrimaryMuscles   []string `json:"primaryMuscles"`
			SecondaryMuscles []string `json:"secondaryMuscles"`
		} `json:"exercises"`
	} `json:"categories"`
}

func main() {
	out := flag.String("out", "internal/containers/workouts/knowledge/exercises.json", "file to write")

	flag.Parse()

	if err := run(context.Background(), *out); err != nil {
		fmt.Fprintln(os.Stderr, "exercisecatalog:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, out string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	profile, err := fit.DefaultProfile()
	if err != nil {
		return err
	}

	client := &http.Client{Timeout: time.Minute}
	k := knowledge{Source: baseURL, Catalogs: map[string]map[string][]string{}, Titles: map[string]string{}, Muscles: map[string]muscles{}}

	props, err := get(ctx, client, titlesURL)
	if err != nil {
		return fmt.Errorf("exercise titles: %w", err)
	}

	titles := parseTitles(props)

	for _, name := range slices.Sorted(maps.Keys(catalogFiles)) {
		body, err := get(ctx, client, baseURL+catalogFiles[name])
		if err != nil {
			return fmt.Errorf("%s: %w", catalogFiles[name], err)
		}

		kept, dropped, worked, err := encodable(body, profile)
		if err != nil {
			return fmt.Errorf("%s: %w", catalogFiles[name], err)
		}

		mergeMuscles(k.Muscles, worked)

		for _, id := range dropped {
			fmt.Fprintf(os.Stderr, "%s: no FIT value for %s\n", name, id)
		}

		k.Catalogs[name] = kept

		for category, names := range kept {
			for _, n := range names {
				t, ok := titles[category+"_"+n]
				if !ok {
					return fmt.Errorf("%s: no title for %s/%s", name, category, n)
				}

				k.Titles[category+"/"+n] = t
			}
		}
	}

	b, err := json.MarshalIndent(k, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(out, append(b, '\n'), 0o600)
}

// encodable splits one Garmin Connect file into the exercises the FIT
// profile can encode, by category, and the CATEGORY/NAME ids it cannot. worked
// holds the muscles of the kept exercises that list a primary one.
func encodable(data []byte, p *fit.Profile) (kept map[string][]string, dropped []string, worked map[string]muscles, err error) {
	var c connectCatalog
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, nil, nil, err
	}

	if len(c.Categories) == 0 {
		return nil, nil, nil, errors.New("no exercise categories")
	}

	kept, dropped, worked = map[string][]string{}, []string{}, map[string]muscles{}

	for category, list := range c.Categories {
		for name, e := range list.Exercises {
			if _, _, ok := p.Exercise(category, name); !ok {
				dropped = append(dropped, category+"/"+name)
				continue
			}

			kept[category] = append(kept[category], name)

			if len(e.PrimaryMuscles) > 0 {
				primary := muscleNames(e.PrimaryMuscles)
				worked[category+"/"+name] = muscles{Primary: primary, Secondary: muscleNames(e.SecondaryMuscles, primary...)} // Connect repeats some primary muscles as secondary
			}
		}

		slices.Sort(kept[category])
	}

	slices.Sort(dropped)

	return kept, dropped, worked, nil
}

// mergeMuscles adds one list's muscles to those collected so far. Lists are
// read in name order, and the first one that gives an exercise muscles wins,
// since another list may leave them out.
func mergeMuscles(all, list map[string]muscles) {
	for id, m := range list {
		if _, known := all[id]; !known {
			all[id] = m
		}
	}
}

// muscleNames copies a muscle list without repeats and without the muscles
// in skip, correcting a misspelling in Garmin Connect's Pilates list.
func muscleNames(list []string, skip ...string) []string {
	out := make([]string, 0, len(list))

	for _, m := range list {
		if m == "ADDDUCTORS" {
			m = "ADDUCTORS"
		}

		if !slices.Contains(out, m) && !slices.Contains(skip, m) {
			out = append(out, m)
		}
	}

	return out
}

// parseTitles reads Garmin Connect's exercise_types.properties, whose lines
// are CATEGORY_NAME=Title.
func parseTitles(data []byte) map[string]string {
	titles := map[string]string{}

	for line := range strings.Lines(string(data)) {
		key, title, ok := strings.Cut(strings.TrimRight(line, "\r\n"), "=")
		if ok && key != "" && title != "" {
			titles[key] = title
		}
	}

	return titles
}

func get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}

	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCatalog+1))
	if err != nil {
		return nil, err
	}

	if len(body) > maxCatalog {
		return nil, fmt.Errorf("answer is larger than %d bytes", maxCatalog)
	}

	return body, nil
}
