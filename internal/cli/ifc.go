package cli

import (
	"bytes"
	"cmp"
	"context"
	"flag"
	"os"
	"regexp"

	"github.com/layer87-labs/nosquare/fault"
	"github.com/layer87-labs/nosquare/ifc"
)

func exportIFCCommand(a *app, flags *flag.FlagSet) func(context.Context, []string) (result, error) {
	target := flags.String("output", "", "file to write (default: <building>.ifc in the current directory)")
	return func(ctx context.Context, args []string) (result, error) {
		source, err := directory(args, 0)
		if err != nil {
			return result{}, err
		}
		g, _, date, err := a.geometryOf(ctx, source)
		if err != nil {
			return result{}, err
		}
		var out bytes.Buffer
		count, err := ifc.Write(ctx, &out, g, ifc.Options{Language: a.lang, Date: date})
		if err != nil {
			return result{}, err
		}
		file := cmp.Or(*target, plainName(g.Building.ID)+".ifc")
		if err := os.WriteFile(file, out.Bytes(), 0o644); err != nil {
			return result{}, fault.Wrap(fault.IO, file, err)
		}
		var lost []string
		for _, x := range count.Lost {
			line := a.t("%s is missing in the file, or its shape is: %s", x.ID, x.Reason)
			if x.With != "" {
				line = x.ID + ": " + x.Reason
			}
			lost = append(lost, line)
		}
		return result{
			data: struct {
				File    string     `json:"file"`
				Bytes   int        `json:"bytes"`
				Objects ifc.Count  `json:"objects"`
				Lost    []ifc.Lost `json:"lost,omitempty"`
			}{file, out.Len(), count.Count, count.Lost},
			lines: append([]string{
				a.t("wrote %s (%.1f MB)", file, float64(out.Len())/1e6),
				a.t("%d storeys, %d rooms, %d walls, %d openings, %d slabs", count.Storeys, count.Spaces, count.Walls,
					count.Openings, count.Slabs),
				a.t("pipes, cables, furniture, the plot and what was made from a template (steps, partitions, shower screens, terrace roofs) are not in an IFC file yet"),
			}, lost...),
			next: "open the file in a BIM program or in a viewer for IFC",
		}, nil
	}
}

// plainName is an id as the name of a file. A geometry.json from elsewhere must not choose the directory.
func plainName(id string) string {
	if !regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,99}$`).MatchString(id) {
		return "building"
	}
	return id
}
