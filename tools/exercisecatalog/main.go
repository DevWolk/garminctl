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
	Titles   map[string]string              `json:"titles"` // CATEGORY/NAME → English title
}

// connectCatalog is the shape of one Garmin Connect exercise file.
type connectCatalog struct {
	Categories map[string]struct {
		Exercises map[string]json.RawMessage `json:"exercises"`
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
	k := knowledge{Source: baseURL, Catalogs: map[string]map[string][]string{}, Titles: map[string]string{}}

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

		kept, dropped, err := encodable(body, profile)
		if err != nil {
			return fmt.Errorf("%s: %w", catalogFiles[name], err)
		}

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
// profile can encode, by category, and the CATEGORY/NAME ids it cannot.
func encodable(data []byte, p *fit.Profile) (map[string][]string, []string, error) {
	var c connectCatalog
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, nil, err
	}

	if len(c.Categories) == 0 {
		return nil, nil, errors.New("no exercise categories")
	}

	kept := map[string][]string{}
	dropped := []string{}

	for category, list := range c.Categories {
		for name := range list.Exercises {
			if _, _, ok := p.Exercise(category, name); ok {
				kept[category] = append(kept[category], name)
			} else {
				dropped = append(dropped, category+"/"+name)
			}
		}

		slices.Sort(kept[category])
	}

	slices.Sort(dropped)

	return kept, dropped, nil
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
