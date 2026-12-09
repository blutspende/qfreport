package qfreportpdf_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/blutspende/qfreportpdf"
)

func TestTablePagination(t *testing.T) {
	const document = `{
		"page":{"size":"custom","orientation":"landscape","unit":"mm","width":120,"height":70,
			"margin":{"top":5,"right":5,"bottom":5,"left":5}},
		"fonts":{},"dataSources":{"rows":{"kind":"table","columns":[
			{"name":"id","type":"string"},{"name":"group","type":"string"}]}},
		"bands":[%s]}`
	band := func(id, kind string, height int, text, options string) string {
		return fmt.Sprintf(`{"id":%q,"kind":%q,"height":%d,%s"elements":[
			{"id":"text","name":"Text","type":"text","rect":{"x":0,"y":0,"w":100,"h":3},
			"style":{"size":6},"text":%q}]}`, id, kind, height, options, text)
	}
	const source = `"dataSource":"rows",`
	const group = source + `"groupBy":["group"],`
	const enabled = `"repeatOnPageBreak":true,`
	const disabled = `"repeatOnPageBreak":false,`
	layout := func(tableFlag, groupFlag string, detailHeight int) []byte {
		return []byte(fmt.Sprintf(document, strings.Join([]string{
			band("intro", "reportHeader", 10, "Order", ""),
			band("columns", "tableHeader", 6, "Columns:[rows.id]", source+tableFlag),
			band("units", "child", 2, "Units", ""),
			band("masthead", "pageHeader", 5, "Report", ""),
			band("group", "groupHeader", 4, "Group:[rows.id]", group+groupFlag),
			band("value", "detail", detailHeight, "[rows.id]", source),
			band("extra", "child", 2, "detail", ""),
			band("end", "groupFooter", 2, "End:[rows.id]", group),
			band("appendix", "reportFooter", 50, "Appendix", ""),
			band("page", "pageFooter", 5, "P[PAGE()]/[PAGETOTAL()]", ""),
		}, ",")))
	}
	const records = `{"rows":[{"id":"solo"},{"id":"A1","group":"A"},{"id":"B1","group":"B"},
		{"id":"A2","group":"A"},{"id":"B2","group":"B"},{"id":"B3","group":"B"},
		{"id":"B4","group":"B"},{"id":"B5","group":"B"}]}`
	check := func(t *testing.T, template []byte, data string, want []string) {
		t.Helper()
		pdf, err := qfreportpdf.Generate(template, []byte(data))
		if err != nil {
			t.Fatal(err)
		}
		text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
		pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
		for i, page := range pages {
			pages[i] = strings.Join(strings.Fields(page), " ")
		}
		if !slices.Equal(pages, want) {
			t.Fatalf("pages = %q, want %q", pages, want)
		}
	}
	t.Run("flat table with one optional flag", func(t *testing.T) {
		const data = `{"rows":[{"id":"one"},{"id":"two"},{"id":"three"}]}`
		flat := func(flag string) []byte {
			header := band("columns", "tableHeader", 10, "Columns", source+flag)
			row := band("row", "detail", 20, "[rows.id]", source)
			return []byte(fmt.Sprintf(document, header+","+row))
		}
		check(t, flat(""), data, []string{"Columns one two", "three"})
		check(t, flat(enabled), data, []string{"Columns one two", "Columns three"})
	})
	t.Run("missing key and single-row empty-key group", func(t *testing.T) {
		check(t, layout("", "", 8), `{"rows":[{"id":"missing"},{"id":"empty","group":""}]}`, []string{
			"Report Order Columns:missing Units missing detail Group:empty empty detail End:empty P1/2",
			"Report Appendix P2/2",
		})
	})
	for _, tc := range []struct{ name, flag string }{{"default", ""}, {"disabled", disabled}} {
		t.Run(tc.name, func(t *testing.T) {
			check(t, layout(tc.flag, tc.flag, 8), records, []string{
				"Report Order Columns:solo Units solo detail P1/4",
				"Report Group:A1 A1 detail A2 detail End:A1 Group:B1 B1 detail B2 detail P2/4",
				"Report B3 detail B4 detail B5 detail End:B1 P3/4",
				"Report Appendix P4/4",
			})
		})
	}
	t.Run("repeat headers with their first row and children", func(t *testing.T) {
		check(t, layout(enabled, enabled, 8), records, []string{
			"Report Order Columns:solo Units solo detail P1/5",
			"Report Columns:solo Units Group:A1 A1 detail A2 detail End:A1 Group:B1 B1 detail P2/5",
			"Report Columns:solo Units Group:B1 B2 detail B3 detail B4 detail P3/5",
			"Report Columns:solo Units Group:B1 B5 detail End:B1 P4/5",
			"Report Appendix P5/5",
		})
	})
	t.Run("only table heading repeats", func(t *testing.T) {
		check(t, layout(enabled, disabled, 8), records, []string{
			"Report Order Columns:solo Units solo detail P1/4",
			"Report Columns:solo Units Group:A1 A1 detail A2 detail End:A1 Group:B1 B1 detail P2/4",
			"Report Columns:solo Units B2 detail B3 detail B4 detail B5 detail End:B1 P3/4",
			"Report Appendix P4/4",
		})
	})
	t.Run("move the heading with the first row on an exact fit", func(t *testing.T) {
		check(t, layout(enabled, enabled, 34), `{"rows":[{"id":"one","group":"A"}]}`, []string{
			"Report Order P1/3",
			"Report Columns:one Units Group:one one detail End:one P2/3",
			"Report Appendix P3/3",
		})
	})
	t.Run("empty table", func(t *testing.T) {
		check(t, layout(enabled, enabled, 8), `{"rows":[]}`, []string{"Report Order P1/2", "Report Appendix P2/2"})
	})
	t.Run("header and row exceed the printable area", func(t *testing.T) {
		pdf, err := qfreportpdf.Generate(layout(enabled, enabled, 47), []byte(records))
		if pdf != nil || err == nil || !strings.Contains(err.Error(), "printable") {
			t.Fatalf("Generate returned %d bytes, %v", len(pdf), err)
		}
	})
	t.Run("each table needs its own detail", func(t *testing.T) {
		bands := []string{
			band("first", "tableHeader", 6, "First table", source),
			band("sample", "groupHeader", 4, "Group [rows.group]", group),
			band("second", "tableHeader", 6, "Second table", source),
			band("row", "detail", 8, "[rows.id]", source),
		}
		template := []byte(fmt.Sprintf(document, strings.Join(bands, ",")))
		pdf, err := qfreportpdf.Generate(template, []byte(records))
		if pdf != nil || err == nil || !strings.Contains(err.Error(), `table header "first" requires a following detail`) {
			t.Fatalf("Generate returned %d bytes, %v; want a template error naming the first table", len(pdf), err)
		}
	})
}

func TestGroupHeaderRepeatWithoutTableHeader(t *testing.T) {
	const document = `{
		"page":{"size":"custom","orientation":"landscape","unit":"mm","width":100,"height":50,"margin":{"top":5,"right":5,"bottom":5,"left":5}},
		"fonts":{},"dataSources":{"rows":{"kind":"table","columns":[{"name":"id","type":"string"}]}},
		"bands":[
			{"id":"intro","kind":"reportHeader","height":10,"elements":[
				{"id":"intro-text","name":"Order","type":"text","rect":{"x":0,"y":0,"w":80,"h":8},"style":{},"text":"Order"}]},
			{"id":"heading","kind":"groupHeader","dataSource":"rows","groupExpr":"all","repeatOnPageBreak":true,"height":10,"elements":[
				{"id":"caption","name":"Caption","type":"text","rect":{"x":0,"y":0,"w":80,"h":8},"style":{},"text":"First [rows.id]"}]},
			{"id":"row","kind":"detail","dataSource":"rows","height":10,"elements":[
				{"id":"value","name":"Value","type":"text","rect":{"x":0,"y":0,"w":80,"h":8},"style":{},"text":"[rows.id]"}]}]}`
	pdf, err := qfreportpdf.Generate([]byte(document), []byte(`{"rows":[{"id":"one"},{"id":"two"},{"id":"three"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	pages := strings.Split(strings.TrimSuffix(string(poppler(t, pdf, "pdftotext", "-layout", "-", "-")), "\f"), "\f")
	if len(pages) != 2 || strings.Join(strings.Fields(pages[0]), " ") != "Order First one one two" ||
		strings.Join(strings.Fields(pages[1]), " ") != "First one three" {
		t.Fatalf("group continuation pages = %q", pages)
	}
}

func TestTableHeaderValidation(t *testing.T) {
	const document = `{
		"page":{"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,"margin":{"top":10,"right":10,"bottom":10,"left":10}},
		"fonts":{},"dataSources":{"rows":{"kind":"table","columns":[{"name":"id","type":"string"}]}},
		"bands":[{"id":"test","height":5,"elements":[],%s}]}`
	for _, tc := range []struct{ fields, message string }{
		{`"kind":"detail","dataSource":"rows","repeatOnPageBreak":true`, "template:"},
		{`"kind":"groupHeader","groupExpr":"all","repeatOnPageBreak":"true"`, "repeatOnPageBreak"},
		{`"kind":"groupHeader","groupExpr":"all","repeatOnPageBreak":true`, "data source"},
		{`"kind":"tableHeader"`, "dataSource"},
		{`"kind":"tableHeader","dataSource":"rows"`, "following detail"},
	} {
		pdf, err := qfreportpdf.Generate([]byte(fmt.Sprintf(document, tc.fields)), []byte(`{"rows":[]}`))
		if pdf != nil || err == nil || !strings.Contains(err.Error(), tc.message) {
			t.Errorf("%s: got %d bytes, %v", tc.fields, len(pdf), err)
		}
	}
}
