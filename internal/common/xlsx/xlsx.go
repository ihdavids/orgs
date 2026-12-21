// Package xlsx reads and writes the part of an .xlsx workbook a table needs:
// one sheet of cells as text. A workbook is a zip of XML parts, so this is
// archive/zip and encoding/xml with no library: Read takes a sheet's cells
// (shared strings, inline strings, numbers, booleans, and numbers in a date
// format as ISO days), Write makes a one-sheet workbook with a bold header.
// Formulas are read as their cached values; nothing else (styles, merged
// cells, charts) survives a round trip.
package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type relsXML struct {
	Rels []struct {
		Id     string `xml:"Id,attr"`
		Target string `xml:"Target,attr"`
	} `xml:"Relationship"`
}

type workbookXML struct {
	Sheets []struct {
		Name string `xml:"name,attr"`
		Rid  string `xml:"http://schemas.openxmlformats.org/officeDocument/2006/relationships id,attr"`
	} `xml:"sheets>sheet"`
	Date1904 struct {
		Value string `xml:"date1904,attr"`
	} `xml:"workbookPr"`
}

type richText struct {
	T string `xml:"t"`
	R []struct {
		T string `xml:"t"`
	} `xml:"r"`
}

func (r richText) text() string {
	if len(r.R) == 0 {
		return r.T
	}
	var b strings.Builder
	for _, x := range r.R {
		b.WriteString(x.T)
	}
	return b.String()
}

type sstXML struct {
	SI []richText `xml:"si"`
}

type stylesXML struct {
	NumFmts []struct {
		Id   int    `xml:"numFmtId,attr"`
		Code string `xml:"formatCode,attr"`
	} `xml:"numFmts>numFmt"`
	Xfs []struct {
		NumFmt int `xml:"numFmtId,attr"`
	} `xml:"cellXfs>xf"`
}

type sheetXML struct {
	Rows []struct {
		R     int `xml:"r,attr"`
		Cells []struct {
			Ref string   `xml:"r,attr"`
			T   string   `xml:"t,attr"`
			S   int      `xml:"s,attr"`
			V   string   `xml:"v"`
			Is  richText `xml:"is"`
		} `xml:"c"`
	} `xml:"sheetData>row"`
}

func readPart(files map[string]*zip.File, name string, v interface{}) error {
	f, ok := files[name]
	if !ok {
		return fmt.Errorf("the workbook has no %s", name)
	}
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, 256<<20))
	if err != nil {
		return err
	}
	return xml.Unmarshal(data, v)
}

// Sheets names the workbook's sheets in order.
func Sheets(data []byte) ([]string, error) {
	files, wb, _, err := open(data)
	_ = files
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, s := range wb.Sheets {
		out = append(out, s.Name)
	}
	return out, nil
}

func open(data []byte) (map[string]*zip.File, workbookXML, relsXML, error) {
	var wb workbookXML
	var rels relsXML
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, wb, rels, fmt.Errorf("not an xlsx workbook: %v", err)
	}
	files := map[string]*zip.File{}
	for _, f := range zr.File {
		files[f.Name] = f
	}
	if err := readPart(files, "xl/workbook.xml", &wb); err != nil {
		return nil, wb, rels, err
	}
	if err := readPart(files, "xl/_rels/workbook.xml.rels", &rels); err != nil {
		return nil, wb, rels, err
	}
	return files, wb, rels, nil
}

var refRe = regexp.MustCompile(`^([A-Z]+)(\d+)$`)

// colIndex is A -> 0, Z -> 25, AA -> 26.
func colIndex(letters string) int {
	n := 0
	for _, c := range letters {
		n = n*26 + int(c-'A'+1)
	}
	return n - 1
}

// ColName is the letters of zero-based column c.
func ColName(c int) string {
	s := ""
	for c++; c > 0; c = (c - 1) / 26 {
		s = string(rune('A'+(c-1)%26)) + s
	}
	return s
}

var builtinDateFmts = map[int]bool{14: true, 15: true, 16: true, 17: true, 18: true, 19: true, 20: true, 21: true, 22: true, 45: true, 46: true, 47: true}

var dateCodeRe = regexp.MustCompile(`(?i)(^|[^"\\])[dmyhs]`)

func isDateCode(code string) bool {
	// Strip quoted text and bracketed colours/conditions before looking for
	// date letters.
	c := regexp.MustCompile(`"[^"]*"|\[[^\]]*\]`).ReplaceAllString(code, "")
	return dateCodeRe.MatchString(c)
}

// serialDate turns a spreadsheet day number into a date, or a date and a
// time when it has a fraction.
func serialDate(v float64, base1904 bool) string {
	epoch := time.Date(1899, 12, 30, 0, 0, 0, 0, time.UTC)
	if base1904 {
		epoch = time.Date(1904, 1, 1, 0, 0, 0, 0, time.UTC)
	}
	days := math.Floor(v)
	secs := math.Round((v - days) * 86400)
	t := epoch.AddDate(0, 0, int(days)).Add(time.Duration(secs) * time.Second)
	if secs == 0 {
		return t.Format("2006-01-02")
	}
	return t.Format("2006-01-02 15:04")
}

// Read answers a sheet's cells as rows of text, the sheet named (the first
// when name is empty). Rows and columns with nothing before them are kept as
// empty cells, so A1 stays the top left; trailing empty cells are dropped.
func Read(data []byte, name string) ([][]string, error) {
	files, wb, rels, err := open(data)
	if err != nil {
		return nil, err
	}
	if len(wb.Sheets) == 0 {
		return nil, fmt.Errorf("the workbook has no sheets")
	}
	sheet := wb.Sheets[0]
	if name != "" {
		found := false
		for _, s := range wb.Sheets {
			if strings.EqualFold(s.Name, name) {
				sheet, found = s, true
				break
			}
		}
		if !found {
			names := []string{}
			for _, s := range wb.Sheets {
				names = append(names, s.Name)
			}
			return nil, fmt.Errorf("the workbook has no sheet %q (it has %s)", name, strings.Join(names, ", "))
		}
	}
	target := ""
	for _, r := range rels.Rels {
		if r.Id == sheet.Rid {
			target = r.Target
		}
	}
	if target == "" {
		return nil, fmt.Errorf("sheet %q has no part", sheet.Name)
	}
	if strings.HasPrefix(target, "/") {
		target = strings.TrimPrefix(target, "/")
	} else {
		target = path.Join("xl", target)
	}
	var sst sstXML
	if _, ok := files["xl/sharedStrings.xml"]; ok {
		if err := readPart(files, "xl/sharedStrings.xml", &sst); err != nil {
			return nil, err
		}
	}
	dateStyle := map[int]bool{}
	var styles stylesXML
	if _, ok := files["xl/styles.xml"]; ok && readPart(files, "xl/styles.xml", &styles) == nil {
		custom := map[int]string{}
		for _, f := range styles.NumFmts {
			custom[f.Id] = f.Code
		}
		for i, xf := range styles.Xfs {
			if builtinDateFmts[xf.NumFmt] {
				dateStyle[i] = true
			} else if code, ok := custom[xf.NumFmt]; ok && isDateCode(code) {
				dateStyle[i] = true
			}
		}
	}
	var sh sheetXML
	if err := readPart(files, target, &sh); err != nil {
		return nil, err
	}
	base1904 := wb.Date1904.Value == "1" || wb.Date1904.Value == "true"
	grid := map[int]map[int]string{}
	maxRow, maxCol := -1, -1
	for ri, row := range sh.Rows {
		r := row.R - 1
		if row.R == 0 {
			r = ri
		}
		for ci, c := range row.Cells {
			col := ci
			if m := refRe.FindStringSubmatch(c.Ref); m != nil {
				col = colIndex(m[1])
				if n, err := strconv.Atoi(m[2]); err == nil {
					r = n - 1
				}
			}
			val := ""
			switch c.T {
			case "s":
				if i, err := strconv.Atoi(strings.TrimSpace(c.V)); err == nil && i >= 0 && i < len(sst.SI) {
					val = sst.SI[i].text()
				}
			case "inlineStr":
				val = c.Is.text()
			case "b":
				if strings.TrimSpace(c.V) == "1" {
					val = "TRUE"
				} else {
					val = "FALSE"
				}
			case "str", "e":
				val = c.V
			default:
				val = c.V
				if f, err := strconv.ParseFloat(strings.TrimSpace(c.V), 64); err == nil {
					if dateStyle[c.S] {
						val = serialDate(f, base1904)
					} else {
						val = strconv.FormatFloat(f, 'f', -1, 64)
					}
				}
			}
			if val == "" {
				continue
			}
			if grid[r] == nil {
				grid[r] = map[int]string{}
			}
			grid[r][col] = val
			if r > maxRow {
				maxRow = r
			}
			if col > maxCol {
				maxCol = col
			}
		}
	}
	out := [][]string{}
	for r := 0; r <= maxRow; r++ {
		row := []string{}
		last := -1
		for c := 0; c <= maxCol; c++ {
			v := grid[r][c]
			row = append(row, v)
			if v != "" {
				last = c
			}
		}
		out = append(out, row[:last+1])
	}
	return out, nil
}

func esc(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// No leading zero but a lone one (0, 0.5): 007 and zip codes are codes, not
// numbers, and would lose their zeros.
var numberRe = regexp.MustCompile(`^-?((0|[1-9]\d*)(\.\d*)?|\.\d+)([eE][-+]?\d+)?$`)

// Write makes a workbook of one sheet called sheet, rows as given; with
// header the first row is bold and frozen. A cell that reads as a plain
// number is written as one, everything else as text.
func Write(rows [][]string, sheet string, header bool) ([]byte, error) {
	if sheet == "" {
		sheet = "Sheet1"
	}
	// Sheet names may not hold : \ / ? * [ ] and are at most 31 long.
	sheet = regexp.MustCompile(`[:\\/?*\[\]]`).ReplaceAllString(sheet, " ")
	if r := []rune(sheet); len(r) > 31 {
		sheet = string(r[:31])
	}
	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n")
	sb.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">`)
	if header && len(rows) > 1 {
		sb.WriteString(`<sheetViews><sheetView workbookViewId="0"><pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/></sheetView></sheetViews>`)
	}
	sb.WriteString(`<sheetData>`)
	for r, row := range rows {
		fmt.Fprintf(&sb, `<row r="%d">`, r+1)
		for c, v := range row {
			if v == "" {
				continue
			}
			ref := ColName(c) + strconv.Itoa(r+1)
			style := ""
			if header && r == 0 {
				style = ` s="1"`
			}
			t := strings.TrimSpace(v)
			if numberRe.MatchString(t) && !(header && r == 0) {
				fmt.Fprintf(&sb, `<c r="%s"%s><v>%s</v></c>`, ref, style, t)
			} else {
				fmt.Fprintf(&sb, `<c r="%s"%s t="inlineStr"><is><t xml:space="preserve">%s</t></is></c>`, ref, style, esc(v))
			}
		}
		sb.WriteString(`</row>`)
	}
	sb.WriteString(`</sheetData></worksheet>`)

	parts := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/><Override PartName="/xl/worksheets/sheet1.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/><Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="` + esc(sheet) + `" sheetId="1" r:id="rId1"/></sheets></workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><fonts count="2"><font><sz val="11"/><name val="Calibri"/></font><font><b/><sz val="11"/><name val="Calibri"/></font></fonts><fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="2"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="0" borderId="0" xfId="0" applyFont="1"/></cellXfs></styleSheet>`},
		{"xl/worksheets/sheet1.xml", sb.String()},
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, p := range parts {
		w, err := zw.Create(p.name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write([]byte(p.body)); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
