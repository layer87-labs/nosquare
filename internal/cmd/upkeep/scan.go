package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
)

// scan is the part of a report of grype that is used here.
type scan struct {
	Matches []struct {
		Vulnerability struct {
			ID       string `json:"id"`
			Severity string `json:"severity"`
			Fix      struct {
				Versions  []string `json:"versions"`
				State     string   `json:"state"`
				Available []struct {
					Date string `json:"date"`
				} `json:"available"`
			} `json:"fix"`
		} `json:"vulnerability"`
		Artifact struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		} `json:"artifact"`
	} `json:"matches"`
}

type finding struct {
	ID, Severity, Name, Version, Fixed string
	Since                              time.Time // the fix exists; zero if nobody knows since when
}

var (
	plainID   = regexp.MustCompile(`^[A-Z]+-[\w-]+$`)
	plainName = regexp.MustCompile(`^[\w@.+~:/-]*$`)
)

// fixable are the problems for which there is a version without them. The others nobody here can solve; they are in the
// security tab.
func fixable(reports ...[]byte) (map[string]finding, error) {
	found := map[string]finding{}
	for _, data := range reports {
		var s scan
		if err := json.Unmarshal(data, &s); err != nil {
			return nil, err
		}
		if s.Matches == nil {
			return nil, fmt.Errorf("this is no report")
		}
		for _, m := range s.Matches {
			v := m.Vulnerability
			if v.Fix.State != "fixed" {
				continue
			}
			// these texts end up in the changelog and in an issue
			if !plainID.MatchString(v.ID) || !plainName.MatchString(m.Artifact.Name) || !plainName.MatchString(m.Artifact.Version) ||
				slices.ContainsFunc(v.Fix.Versions, func(version string) bool { return !plainName.MatchString(version) }) {
				return nil, fmt.Errorf("a strange name in the report: %q %q", v.ID, m.Artifact.Name)
			}
			f := finding{ID: v.ID, Severity: v.Severity, Name: m.Artifact.Name, Version: m.Artifact.Version, Fixed: strings.Join(v.Fix.Versions, ", ")}
			for _, a := range v.Fix.Available {
				if day, err := time.Parse(time.DateOnly, a.Date[:min(10, len(a.Date))]); err == nil && (f.Since.IsZero() || day.Before(f.Since)) {
					f.Since = day
				}
			}
			found[f.ID+" "+f.Name] = f
		}
	}
	return found, nil
}

// solved returns a line for the changelog about the problems of the release that are gone on main, or "".
func solved(released, main map[string]finding) string {
	ids := map[string][]string{}
	for key, f := range released {
		if _, still := main[key]; !still {
			ids[f.Name] = append(ids[f.Name], f.ID)
		}
	}
	if len(ids) == 0 {
		return ""
	}
	var parts []string
	for _, name := range slices.Sorted(maps.Keys(ids)) {
		slices.Sort(ids[name])
		label := "`" + name + "`"
		if name == "stdlib" {
			label = "Go"
		}
		parts = append(parts, label+" ("+strings.Join(ids[name], ", ")+")")
	}
	return "- New versions of parts with known problems: " + strings.Join(parts, ", ") + "."
}

// grace is the time in which updates usually solve a problem by themselves.
const grace = 3 * 24 * time.Hour

// open is the text of the issue about serious problems that are still on main although there is a fix, or "".
func open(main map[string]finding, now time.Time) string {
	var rows []string
	for _, key := range slices.Sorted(maps.Keys(main)) {
		f := main[key]
		if f.Severity != "High" && f.Severity != "Critical" || now.Sub(f.Since) < grace {
			continue
		}
		rows = append(rows, fmt.Sprintf("| %s | %s | `%s` %s | %s |", f.ID, f.Severity, f.Name, f.Version, f.Fixed))
	}
	if len(rows) == 0 {
		return ""
	}
	return "Something in the image has a known problem, a version without it exists, and it has not come in by itself. " +
		"Usually an update waits for a person: look for pull requests with the label `needs a person`.\n\n" +
		"| Problem | Severity | Part | Solved in |\n|---|---|---|---|\n" + strings.Join(rows, "\n") +
		"\n\nThe workflow `upkeep` keeps this issue up to date and closes it.\n"
}
