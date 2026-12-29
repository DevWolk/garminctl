package application

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/mod/semver"
)

// ReleaseFeed supplies release metadata on request. The caller owns transport,
// caching and credentials; no action opens a watch or a background job.
type ReleaseFeed interface {
	Releases(context.Context) ([]Release, error)
}

// releaseCheck compares a full semantic version, with or without a leading v,
// against one channel.
type releaseCheck struct {
	version    string
	prerelease bool
}

func selectReleaseSnapshot(ctx context.Context, check releaseCheck, current string, releases []Release) (*CheckResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	history, err := channelHistory(releases, check.prerelease)
	if err != nil {
		return nil, err
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	result := &CheckResult{CurrentVersion: check.version, History: history}
	if len(history) > 0 && semver.Compare(semanticVersion(history[0].Tag), current) > 0 {
		candidate := history[0]
		result.Available = &candidate
	}

	return result, nil
}

func channelHistory(releases []Release, includePrerelease bool) ([]Release, error) {
	history := make([]Release, 0, len(releases))
	seen := make(map[string]bool, len(releases))

	for _, release := range releases {
		version := semanticVersion(release.Tag)
		if release.Draft || version == "" {
			continue
		}

		release.Prerelease = release.Prerelease || semver.Prerelease(version) != ""
		if release.Prerelease && !includePrerelease {
			continue
		}

		if seen[release.Tag] {
			return nil, fmt.Errorf("duplicate application release tag %q", release.Tag)
		}

		seen[release.Tag] = true
		history = append(history, release)
	}

	slices.SortFunc(history, compareReleases)

	return history, nil
}

func compareReleases(left, right Release) int {
	if order := semver.Compare(semanticVersion(left.Tag), semanticVersion(right.Tag)); order != 0 {
		return -order
	}

	// Equal precedence, including different build metadata, needs a repeatable
	// display order. This tie-breaker must never decide whether to upgrade.
	return strings.Compare(left.Tag, right.Tag)
}

// semanticVersion accepts full SemVer with an optional leading v. Go module
// shorthands v1/v1.2 are deliberately excluded from application release tags.
func semanticVersion(tag string) string {
	version := "v" + strings.TrimPrefix(tag, "v")
	core, _, _ := strings.Cut(version, "-")

	core, _, _ = strings.Cut(core, "+")
	if strings.Count(core, ".") != 2 || !semver.IsValid(version) {
		return ""
	}

	return version
}
