package quantity

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"encoding/xml"
	"io"
	"strconv"
	"strings"

	"github.com/layer87-labs/nosquare/internal/i18n"
	"github.com/layer87-labs/nosquare/property"
)

// Where lists the rooms of a line with their counts, storey by storey.
func (l Line) Where(lang string) string {
	var storeys []string
	rooms := map[string][]string{}
	for _, p := range l.Places {
		if rooms[p.Storey] == nil {
			storeys = append(storeys, p.Storey)
		}
		rooms[p.Storey] = append(rooms[p.Storey], p.Name+": "+Number(p.Count, lang))
	}
	parts := make([]string, len(storeys))
	for i, s := range storeys {
		parts[i] = strings.Join(rooms[s], ", ")
		if s != "" {
			parts[i] = s + " – " + parts[i]
		}
	}
	return strings.Join(parts, "; ")
}

// Heading is the answer to "how many", e.g. "Windows: 9".
func (t Total) Heading(lang string) string {
	return t.Name + ": " + Line{Count: t.Count, Unit: t.Unit}.Amount(lang)
}

// ByStorey is the total storey by storey, empty when there is nothing to tell apart.
func (t Total) ByStorey(lang string) string {
	var parts []string
	for _, s := range t.Storeys {
		if s.Storey != "" {
			parts = append(parts, s.Storey+" "+Number(s.Count, lang))
		}
	}
	return strings.Join(parts, ", ")
}

// From says how much of the line was measured, read off a plan or assumed.
func (l Line) From(lang string) string {
	var parts []string
	for _, p := range []struct {
		n    float64
		text string
	}{{l.Basis.Measured, "measured"}, {l.Basis.Plan, "from plan"}, {l.Basis.Assumed, "assumed"}} {
		if p.n > 0 {
			parts = append(parts, Number(p.n, lang)+" "+i18n.T(lang, p.text))
		}
	}
	return strings.Join(parts, ", ")
}

// Amount is the count with its unit.
func (l Line) Amount(lang string) string {
	switch l.Unit {
	case "m2":
		return Number(l.Count, lang) + " m²"
	case "m":
		return Number(l.Count, lang) + " m"
	}
	return Number(l.Count, lang)
}

// Number writes a number as the language does.
func Number(v float64, lang string) string {
	text := strconv.FormatFloat(round2(v), 'f', -1, 64)
	if lang == "de" {
		text = strings.Replace(text, ".", ",", 1)
	}
	return text
}

// cell is a value of a table: text, or a number when it is one.
type cell struct {
	text   string
	number float64
	is     bool
}

func (l *List) table() [][]cell {
	t := func(format string) cell { return cell{text: i18n.T(l.Lang, format)} }
	rows := [][]cell{{t("No."), t("Group"), t("Item"), t("Size"), t("Details"), t("Count"), t("Unit"), t("Rooms"),
		t("measured"), t("from plan"), t("assumed")}}
	num := func(v float64) cell { return cell{number: v, is: true} }
	for _, line := range l.Lines {
		unit := map[string]string{"m2": "m²", "m": "m"}[line.Unit]
		if unit == "" {
			unit = i18n.T(l.Lang, "pcs")
		}
		rows = append(rows, []cell{num(float64(line.Number)), {text: GroupName(line.Group, l.Lang)}, {text: line.Name},
			{text: line.SizeText(l.Lang)}, {text: strings.Join(line.Details, "; ")}, num(line.Count), {text: unit},
			{text: line.Where(l.Lang)}, num(line.Basis.Measured), num(line.Basis.Plan), num(line.Basis.Assumed)})
	}
	// a gap stays visible wherever the table goes
	for _, gap := range l.Gaps {
		rows = append(rows, []cell{{}, t("Not recorded"), {text: gap.Text}})
	}
	for _, note := range l.Notes {
		rows = append(rows, []cell{{}, t("Note"), {text: note}})
	}
	return rows
}

// WriteCSV writes the list as a table; German with semicolons and a byte order mark, as spreadsheets there expect.
func (l *List) WriteCSV(w io.Writer) error {
	var out bytes.Buffer
	c := csv.NewWriter(&out)
	if l.Lang == "de" {
		out.WriteString("\uFEFF")
		c.Comma = ';'
	}
	for _, row := range l.table() {
		record := make([]string, len(row))
		for i, v := range row {
			record[i] = property.Harmless(v.text)
			if v.is {
				record[i] = Number(v.number, l.Lang)
			}
		}
		if err := c.Write(record); err != nil {
			return err
		}
	}
	c.Flush()
	if err := c.Error(); err != nil {
		return err
	}
	_, err := w.Write(out.Bytes())
	return err
}

// The parts of a workbook with one sheet. Texts are inline strings, which a spreadsheet never takes for formulas.
var parts = []struct{ name, content string }{
	{"[Content_Types].xml", `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/></Types>`},
	{"_rels/.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
	{"xl/workbook.xml", `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="Nosquare" sheetId="1" r:id="rId1"/></sheets></workbook>`},
	{"xl/_rels/workbook.xml.rels", `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/></Relationships>`},
}

// WriteXLSX writes the list as a workbook. The same list gives the same bytes.
func (l *List) WriteXLSX(w io.Writer) error {
	return writeWorkbook(w, []int{6, 14, 26, 34, 60, 8, 6, 44, 10, 10, 10}, l.table())
}

// TextXLSX writes rows of texts as a workbook with one sheet; widths are those of the columns in characters.
func TextXLSX(w io.Writer, widths []int, rows [][]string) error {
	cells := make([][]cell, len(rows))
	for i, row := range rows {
		for _, v := range row {
			cells[i] = append(cells[i], cell{text: v})
		}
	}
	return writeWorkbook(w, widths, cells)
}

// TextCSV writes rows of texts as CSV the way of the language, safe to open in a spreadsheet.
func TextCSV(w io.Writer, lang string, rows [][]string) error {
	var out bytes.Buffer
	c := csv.NewWriter(&out)
	if lang == "de" {
		out.WriteString("\uFEFF")
		c.Comma = ';'
	}
	for _, row := range rows {
		record := make([]string, len(row))
		for i, v := range row {
			record[i] = property.Harmless(v)
		}
		if err := c.Write(record); err != nil {
			return err
		}
	}
	c.Flush()
	if err := c.Error(); err != nil {
		return err
	}
	_, err := w.Write(out.Bytes())
	return err
}

func writeWorkbook(w io.Writer, widths []int, rows [][]cell) error {
	var sheet bytes.Buffer
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><cols>`)
	for i, width := range widths {
		n := strconv.Itoa(i + 1)
		sheet.WriteString(`<col min="` + n + `" max="` + n + `" width="` + strconv.Itoa(width) + `" customWidth="1"/>`)
	}
	sheet.WriteString(`</cols><sheetData>`)
	for _, row := range rows {
		sheet.WriteString("<row>")
		for _, v := range row {
			if v.is {
				sheet.WriteString("<c><v>" + strconv.FormatFloat(v.number, 'f', -1, 64) + "</v></c>")
				continue
			}
			sheet.WriteString(`<c t="inlineStr"><is><t xml:space="preserve">`)
			if err := xml.EscapeText(&sheet, []byte(v.text)); err != nil {
				return err
			}
			sheet.WriteString("</t></is></c>")
		}
		sheet.WriteString("</row>")
	}
	sheet.WriteString("</sheetData></worksheet>")

	z := zip.NewWriter(w)
	add := func(name string, content []byte) error {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
		if err != nil {
			return err
		}
		_, err = f.Write(content)
		return err
	}
	for _, p := range parts {
		if err := add(p.name, []byte(xml.Header+p.content)); err != nil {
			return err
		}
	}
	if err := add("xl/worksheets/sheet1.xml", append([]byte(xml.Header), sheet.Bytes()...)); err != nil {
		return err
	}
	return z.Close()
}
