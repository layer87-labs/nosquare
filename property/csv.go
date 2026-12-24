package property

import (
	"cmp"
	"encoding/csv"
	"io"
	"slices"
	"strings"

	"github.com/layer87-labs/nosquare/building"
	"github.com/layer87-labs/nosquare/geometry"
	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/observation"
)

// WriteCSV writes a table for a spreadsheet: a line per object, two columns per property, its value and its source.
// kinds are types or categories; without any, every object with a property is listed.
func WriteCSV(w io.Writer, b *building.Building, g *geometry.Geometry, kinds []string, lang string) (int, error) {
	r := b.Registry
	objects := slices.DeleteFunc(objects(b, lang), func(o Object) bool {
		if len(kinds) == 0 {
			return len(o.Props) == 0
		}
		return !slices.Contains(kinds, o.Kind) && !slices.Contains(kinds, o.Category)
	})
	sizes, sources := map[string][2]*float64{}, map[string]observation.Provenance{}
	for _, o := range g.Openings {
		sizes[o.ID] = [2]*float64{o.Width.Value, o.Height.Value}
		if o.Width.Value != nil && o.Height.Value != nil {
			sources[o.ID] = observation.Weakest(o.Width.Provenance, o.Height.Provenance)
		}
	}
	source := geometry.Sources(b)
	for _, e := range g.Elements {
		width, height := e.Size[0], e.Size[2]
		switch {
		case e.Lengthwise():
			_, width, height = e.Extent()
		case e.On != nil: // a window in the slope: the third number is how thick such a window usually is
			height = e.Size[1]
		}
		// without the depth, which is not in the table
		sizes[e.ID], sources[e.ID] = [2]*float64{&width, &height}, source(e.ID, "width", "height")
	}
	names := map[string]string{}
	for _, s := range b.Storeys {
		for _, room := range s.Rooms {
			names[room.ID] = called(room.Named, lang)
		}
		names[s.ID] = called(s.Named, lang)
	}
	used := Used(r, objects)
	header := []string{"id"}
	for _, title := range []i18n.Text{i18n.M("Name"), i18n.M("Type"), i18n.M("Storey"), i18n.M("Room"), i18n.M("Width (mm)"), i18n.M("Height (mm)"), i18n.M("Weakest source of width and height")} {
		header = append(header, title.In(lang))
	}
	for _, key := range used {
		label := Label(r, key, lang)
		if p, _ := r.Property(key); p.Unit != "" {
			label += " (" + p.Unit + ")"
		}
		header = append(header, label, i18n.T(lang, "Source of %s", Label(r, key, lang)))
	}
	if _, err := io.WriteString(w, "\ufeff"); err != nil { // spreadsheets take it for another encoding otherwise
		return 0, err
	}
	out := csv.NewWriter(w)
	if lang == "de" { // where the comma separates decimals
		out.Comma = ';'
	}
	lines := [][]string{header}
	for _, o := range objects {
		var rooms []string
		for _, id := range o.Rooms {
			rooms = append(rooms, names[id])
		}
		kind := r.Describe(o.Kind, o.Category).Names
		line := []string{o.ID, o.Name, cmp.Or(kind[lang], kind["en"]), names[o.Storey], strings.Join(rooms, ", ")}
		for _, value := range sizes[o.ID] {
			if value == nil {
				line = append(line, "")
			} else {
				line = append(line, Text(r, "", *value, lang))
			}
		}
		source := ""
		switch sources[o.ID] {
		case observation.Survey:
			source = SourceName("survey", lang)
		case observation.Plan:
			source = SourceName("plan", lang)
		case observation.Assumed:
			source = i18n.T(lang, "assumed or only told")
		}
		line = append(line, source)
		for _, key := range used {
			value, there := o.Props[key]
			source := ""
			if there && value != nil {
				source = SourceName(b.PropertySources[o.ID][key], lang)
			}
			line = append(line, Text(r, key, value, lang), source)
		}
		lines = append(lines, line)
	}
	for _, line := range lines {
		for i, cell := range line {
			line[i] = Harmless(cell)
		}
	}
	if err := out.WriteAll(lines); err != nil {
		return 0, err
	}
	return len(objects), nil
}

// Harmless keeps a spreadsheet from reading a cell as a formula.
func Harmless(cell string) string {
	if cell != "" && strings.ContainsRune("=+-@\t\r", rune(cell[0])) {
		if !numeric.MatchString(cell) {
			return "'" + cell
		}
	}
	return cell
}

// SourceName is how people call where a value comes from.
func SourceName(source, lang string) string {
	switch source {
	case "survey", "lidar":
		return i18n.T(lang, "measured")
	case "photo":
		return i18n.T(lang, "photo")
	case "plan":
		return i18n.T(lang, "plan")
	case "statement":
		return i18n.T(lang, "stated")
	case "assumption":
		return i18n.T(lang, "assumed")
	}
	return i18n.T(lang, "model")
}
