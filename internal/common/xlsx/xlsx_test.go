package xlsx

import (
	"archive/zip"
	"bytes"
	"reflect"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	rows := [][]string{{"Item", "Cost", "Note"}, {"tea", "2.5", "a < b & c"}, {"cake", "-3", ""}, {"", "1e3", "007"}}
	data, err := Write(rows, "Costs: 2026", true)
	if err != nil {
		t.Fatal(err)
	}
	names, err := Sheets(data)
	if err != nil || !reflect.DeepEqual(names, []string{"Costs  2026"}) {
		t.Fatalf("sheets %v %v", names, err)
	}
	got, err := Read(data, "")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Item", "Cost", "Note"}, {"tea", "2.5", "a < b & c"}, {"cake", "-3"}, {"", "1000", "007"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("read back %q", got)
	}
	if _, err := Read(data, "Nope"); err == nil {
		t.Fatal("a missing sheet should say so")
	}
}

// A workbook as a spreadsheet writes it: shared strings, a date style, a
// boolean, a gap before column C and row 3.
func TestReadSpreadsheetStyle(t *testing.T) {
	parts := map[string]string{
		"xl/workbook.xml":            `<workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"><sheets><sheet name="One" sheetId="1" r:id="rId1"/><sheet name="Two" sheetId="2" r:id="rId2"/></sheets></workbook>`,
		"xl/_rels/workbook.xml.rels": `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Target="worksheets/sheet1.xml"/><Relationship Id="rId2" Target="/xl/worksheets/sheet2.xml"/></Relationships>`,
		"xl/sharedStrings.xml":       `<sst><si><t>Day</t></si><si><r><t>Ri</t></r><r><t>ch</t></r></si></sst>`,
		"xl/styles.xml":              `<styleSheet><numFmts><numFmt numFmtId="164" formatCode="d\-mmm\-yy"/></numFmts><cellXfs><xf numFmtId="0"/><xf numFmtId="14"/><xf numFmtId="164"/></cellXfs></styleSheet>`,
		"xl/worksheets/sheet1.xml":   `<worksheet><sheetData><row r="1"><c r="A1" t="s"><v>0</v></c><c r="C1" t="s"><v>1</v></c></row><row r="3"><c r="A3" s="1"><v>46027</v></c><c r="B3" t="b"><v>1</v></c><c r="C3" s="2"><v>46027.5</v></c></row></sheetData></worksheet>`,
		"xl/worksheets/sheet2.xml":   `<worksheet><sheetData><row r="1"><c r="B1" t="inlineStr"><is><t>two</t></is></c></row></sheetData></worksheet>`,
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, b := range parts {
		w, _ := zw.Create(n)
		w.Write([]byte(b))
	}
	zw.Close()
	got, err := Read(buf.Bytes(), "")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{{"Day", "", "Rich"}, {}, {"2026-01-05", "TRUE", "2026-01-05 12:00"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %q", got)
	}
	got2, err := Read(buf.Bytes(), "two")
	if err != nil || !reflect.DeepEqual(got2, [][]string{{"", "two"}}) {
		t.Fatalf("sheet two: %q %v", got2, err)
	}
	if ColName(0) != "A" || ColName(25) != "Z" || ColName(26) != "AA" || colIndex("AB") != 27 {
		t.Fatal("column names")
	}
}
