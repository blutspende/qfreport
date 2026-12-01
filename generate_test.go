package qfreportpdf_test

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
	"fmt"
	"image/png"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blutspende/qfreportpdf"
	"golang.org/x/image/font/gofont/goregular"
)

func TestGenerateRejectsUnsupportedDataSourceDeclarations(t *testing.T) {
	const template = `{
		"page":{"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,
			"margin":{"top":15,"right":15,"bottom":15,"left":15}},
		"fonts":{},
		"dataSources":{%q:{"kind":"table","columns":[{"name":%q,"type":"string"}]%s}},
		"bands":[{"id":"title","kind":"title","height":10,"elements":[]}]
	}`
	cases := []struct {
		name   string
		source string
		column string
		extra  string
		want   string
	}{
		{name: "source name with a space", source: "order list", column: "id", want: "invalid propertyName 'order list'"},
		{name: "column name with a space", source: "orders", column: "order id", want: "/dataSources/orders/columns/0/name"},
		{name: "memory source", source: "orders", column: "id", extra: `,"source":"memory"`, want: "additional properties 'source' not allowed"},
		{name: "CSV source", source: "orders", column: "id", extra: `,"source":"csv"`, want: "additional properties 'source' not allowed"},
		{name: "CSV filename", source: "orders", column: "id", extra: `,"csvFileName":"orders.csv"`, want: "csvFileName"},
		{name: "embed flag", source: "orders", column: "id", extra: `,"embed":true`, want: "additional properties 'embed' not allowed"},
		{name: "sample rows", source: "orders", column: "id", extra: `,"samples":[{"id":"ORD-001"}]`, want: "additional properties 'samples' not allowed"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			layout := []byte(fmt.Sprintf(template, tt.source, tt.column, tt.extra))
			data := []byte(fmt.Sprintf(`{%q:[]}`, tt.source))
			pdf, err := qfreportpdf.Generate(layout, data)
			if pdf != nil || err == nil || !strings.HasPrefix(err.Error(), "template:") || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Generate returned %d bytes and error %v, want nil PDF and a template error about %q", len(pdf), err, tt.want)
			}
		})
	}
}

func TestGenerateGroupBandOrder(t *testing.T) {
	template := []byte(`{
		"page": {"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,
			"margin":{"top":15,"right":15,"bottom":15,"left":15}},
		"fonts": {},
		"dataSources": {"orders":{"kind":"table","columns":[{"name":"region","type":"string"},{"name":"id","type":"string"}]}},
		"bands": [
			{"id":"header","kind":"groupHeader","height":8,"dataSource":"orders","groupBy":["region"],"elements":[
				{"id":"region","name":"Region","type":"text","rect":{"x":0,"y":0,"w":80,"h":7},"style":{},"text":"[orders.region]"}]},
			{"id":"detail","kind":"detail","height":8,"dataSource":"orders","elements":[
				{"id":"order","name":"Order","type":"text","rect":{"x":0,"y":0,"w":80,"h":7},"style":{},"text":"[orders.id]"}]},
			{"id":"footer","kind":"groupFooter","height":8,"dataSource":"orders","groupBy":["region"],"elements":[
				{"id":"end","name":"End","type":"text","rect":{"x":0,"y":0,"w":80,"h":7},"style":{},"text":"End [orders.region]"}]}
		]
	}`)
	data := []byte(`{"orders":[
		{"region":"North","id":"N-01"},
		{"region":"South","id":"S-01"},
		{"region":"North","id":"N-02"}
	]}`)
	pdf, err := qfreportpdf.Generate(template, data)
	if err != nil {
		t.Fatal(err)
	}

	text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
	var got []string
	for line := range strings.SplitSeq(string(text), "\n") {
		if trimmed := strings.TrimSpace(line); trimmed != "" {
			got = append(got, trimmed)
		}
	}
	want := []string{"North", "N-01", "N-02", "End North", "South", "S-01", "End South"}
	if !slices.Equal(got, want) {
		t.Fatalf("grouped band order = %q, want %q", got, want)
	}
}

func TestGenerateGroupedResultComments(t *testing.T) {
	const template = `{
		"page":{"size":"custom","orientation":"landscape","unit":"mm","width":110,"height":65,
			"margin":{"top":5,"right":5,"bottom":5,"left":5}},
		"fonts":{},
		"dataSources":{"results":{"kind":"table","columns":[{"name":"sample","type":"string"},
			{"name":"code","type":"string"},{"name":"comment","type":"string"}]}},
		"bands":[
			{"id":"sample","kind":"groupHeader","height":10,"dataSource":"results","groupBy":["sample"],"elements":[
				{"id":"heading","name":"Sample","type":"text","rect":{"x":0,"y":0,"w":95,"h":8},"style":{},"text":"Sample [results.sample]"}]},
			{"id":"result","kind":"detail","height":10,"dataSource":"results","elements":[
				{"id":"code","name":"Result","type":"text","rect":{"x":0,"y":0,"w":95,"h":8},"style":{},"binding":"results.code"}]},
			{"id":"comment","kind":%q,"height":10,"dataSource":"results","elements":[
				{"id":"note","name":"Comment","type":"text","rect":{"x":0,"y":0,"w":95,"h":8},"style":{},"binding":"results.comment"}]}
		]
	}`
	data := []byte(`{"results":[
		{"sample":"EDTA","code":"HGB","comment":"Repeat confirmed"},
		{"sample":"EDTA","code":"PLT","comment":"Platelet clumps"},
		{"sample":"Serum","code":"K","comment":"Slight hemolysis"}
	]}`)
	// The EDTA heading and two result/comment pairs leave only 5 mm for the next 10 mm heading.
	want := []string{"Sample EDTA HGB Repeat confirmed PLT Platelet clumps", "Sample Serum K Slight hemolysis"}
	for _, kind := range []string{"child", "detail"} {
		t.Run(kind, func(t *testing.T) {
			pdf, err := qfreportpdf.Generate([]byte(fmt.Sprintf(template, kind)), data)
			if err != nil {
				t.Fatal(err)
			}
			text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
			pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
			for i, page := range pages {
				pages[i] = strings.Join(strings.Fields(page), " ")
			}
			if !slices.Equal(pages, want) {
				t.Fatalf("results and comments by page = %q, want %q", pages, want)
			}
		})
	}
}

func TestGenerateGroupSections(t *testing.T) {
	const template = `{
		"page":{"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,
			"margin":{"top":10,"right":10,"bottom":10,"left":10}},
		"fonts":{},"dataSources":{"items":{"kind":"table","columns":[
			{"name":"store","type":"string"},{"name":"aisle","type":"string"}]},
			"notes":{"kind":"table","columns":[{"name":"label","type":"string"}]}},
		"bands":[%s]
	}`
	group := func(id, kind, field string) string {
		return fmt.Sprintf(`{"id":%q,"kind":%q,"height":8,"dataSource":"items","groupBy":[%q],"elements":[]}`, id, kind, field)
	}
	stores, endStores := group("stores", "groupHeader", "store"), group("endStores", "groupFooter", "store")
	aisles, endAisles := group("aisles", "groupHeader", "aisle"), group("endAisles", "groupFooter", "aisle")
	const detail = `{"id":"item","kind":"detail","height":8,"dataSource":"items","elements":[]}`
	const note = `{"id":"note","kind":"detail","height":8,"dataSource":"notes","elements":[]}`
	generate := func(bands ...string) ([]byte, error) {
		return qfreportpdf.Generate([]byte(fmt.Sprintf(template, strings.Join(bands, ","))),
			[]byte(`{"items":[{"store":"North","aisle":"Toys"},{"store":"South","aisle":"Toys"}],"notes":[]}`))
	}
	for _, tc := range []struct {
		name, first, second string
		bands               []string
	}{
		{"nested headers", "stores", "aisles", []string{stores, aisles, detail, endAisles, endStores}},
		{"outer footer after inner details", "endAisles", "endStores", []string{stores, detail, aisles, detail, endAisles, detail, endStores}},
		{"mismatched footer", "stores", "endAisles", []string{stores, detail, endAisles}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf, err := generate(tc.bands...)
			if pdf != nil || err == nil || !strings.Contains(err.Error(), tc.first) || !strings.Contains(err.Error(), tc.second) {
				t.Fatalf("Generate returned %d bytes and %v, want an error identifying %q and %q", len(pdf), err, tc.first, tc.second)
			}
		})
	}
	for _, bands := range [][]string{
		{stores, detail, endStores, aisles, detail, endAisles},
		{stores, detail, aisles, detail},
		{detail, endStores, detail, endAisles},
		{stores, detail, note, detail, endAisles},
	} {
		if _, err := generate(bands...); err != nil {
			t.Fatalf("flat groups: %v", err)
		}
	}
}

func TestGenerateChildBands(t *testing.T) {
	const template = `{
		"page":{"size":"custom","orientation":"landscape","unit":"mm","width":110,"height":70,
			"margin":{"top":5,"right":5,"bottom":5,"left":5}},
		"fonts":{},
		"dataSources":{"results":{"kind":"table","columns":[{"name":"sample","type":"string"},
			{"name":"code","type":"string"},{"name":"comment","type":"string"}]}},
		"bands":[%s]
	}`
	band := func(id, kind, extra, text string) string {
		return fmt.Sprintf(`{"id":%q,"kind":%q,"height":5%s,"elements":[
			{"id":"text","name":"Text","type":"text","rect":{"x":0,"y":0,"w":95,"h":5},"style":{},"text":%q}]}`, id, kind, extra, text)
	}
	group := `,"dataSource":"results","groupBy":["sample"]`
	data := []byte(`{"results":[
		{"sample":"EDTA","code":"HGB","comment":"Repeat confirmed"},
		{"sample":"EDTA","code":"PLT","comment":"Platelet clumps"},
		{"sample":"Serum","code":"K","comment":"Slight hemolysis"}
	]}`)

	t.Run("each parent kind", func(t *testing.T) {
		bands := strings.Join([]string{
			band("page", "pageHeader", "", "Lab report"),
			band("patient", "child", "", "Patient 42"),
			band("sample", "groupHeader", group, "Sample [results.sample]"),
			band("columns", "child", "", "Code / comment"),
			band("result", "detail", `,"dataSource":"results"`, "[results.code]"),
			band("comment", "child", "", "[results.comment]"),
			band("end", "groupFooter", group, "End [results.sample]"),
			band("signed", "child", "", "Validated [results.sample]"),
			band("footer", "pageFooter", "", "Page [PAGE()]"),
			band("legend", "child", "", "Confidential"),
		}, ",")
		pdf, err := qfreportpdf.Generate([]byte(fmt.Sprintf(template, bands)), data)
		if err != nil {
			t.Fatal(err)
		}
		text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
		pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
		for i, page := range pages {
			pages[i] = strings.Join(strings.Fields(page), " ")
		}
		// Header and footer children leave 40 mm, so each sample's eight 5 mm bands fill one page.
		want := []string{
			"Lab report Patient 42 Sample EDTA Code / comment HGB Repeat confirmed PLT Platelet clumps End EDTA Validated EDTA Page 1 Confidential",
			"Lab report Patient 42 Sample Serum Code / comment K Slight hemolysis End Serum Validated Serum Page 2 Confidential",
		}
		if !slices.Equal(pages, want) {
			t.Fatalf("pages = %q, want %q", pages, want)
		}
	})

	for _, tc := range []struct{ name, bands, want string }{
		{"first band", band("note", "child", "", "Note"), "template.bands[0].kind: a child band must follow another band"},
		{"other source", band("page", "pageHeader", "", "Lab report") + "," + band("note", "child", `,"dataSource":"results"`, "[results.code]"),
			`template.bands[1].dataSource: source "results" differs from band "page"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf, err := qfreportpdf.Generate([]byte(fmt.Sprintf(template, tc.bands)), data)
			if pdf != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Generate returned %d bytes and error %v, want nil PDF and %q", len(pdf), err, tc.want)
			}
		})
	}
}

func TestGenerateTypedCells(t *testing.T) {
	template := []byte(`{
		"page":{"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,
			"margin":{"top":10,"right":10,"bottom":10,"left":10}},
		"fonts":{},
		"dataSources":{"rows":{"kind":"table","columns":[{"name":"id","type":"integer"},
			{"name":"reading","type":"decimal"},{"name":"flag","type":"boolean"}]}},
		"bands":[{"id":"row","kind":"detail","height":9,"dataSource":"rows","elements":[
			{"id":"cells","name":"Cells","type":"text","rect":{"x":0,"y":0,"w":180,"h":8},"style":{},
				"text":"ID=([rows.id]) reading=([rows.reading]) flag=([rows.flag])"}]}]
	}`)
	for _, tc := range []struct{ name, data, want string }{
		{"values and blanks", `{"rows":[{"id":9007199254740993,"reading":1.2300,"flag":false},{"id":0,"reading":null}]}`,
			"ID=(9007199254740993) reading=(1.2300) flag=(false) ID=(0) reading=() flag=()"},
		{"empty table", `{"rows":[]}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf, err := qfreportpdf.Generate(template, []byte(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
			if got := strings.Join(strings.Fields(string(text)), " "); got != tc.want {
				t.Fatalf("printed cells = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGeneratePaginationReservesHeaderAndFooterSpace(t *testing.T) {
	const template = `{
		"page":{"size":"custom","orientation":"portrait","unit":"mm","width":100,"height":140.7,
			"margin":{"top":10.3,"right":10,"bottom":10.3,"left":10}},
		"fonts":{},
		"dataSources":{"rows":{"kind":"table","columns":[{"name":"value","type":"string"}]}},
		"bands":[
			{"id":"page-header","kind":"pageHeader","height":18.1,"elements":[]},
			{"id":"column-header","kind":"columnHeader","height":12,"elements":[]},
			{"id":"detail","kind":"detail","height":%d,"dataSource":"rows","elements":[
				{"id":"value","name":"Value","type":"text","rect":{"x":0,"y":0,"w":80,"h":7},"style":{},"text":"[rows.value]"}]},
			{"id":"column-footer","kind":"columnFooter","height":12,"elements":[]},
			{"id":"page-footer","kind":"pageFooter","height":8,"elements":[]}
		]
	}`
	data := []byte(`{"rows":[{"value":"first"},{"value":"second"}]}`)

	t.Run("oversized detail", func(t *testing.T) {
		pdf, err := qfreportpdf.Generate([]byte(fmt.Sprintf(template, 80)), data)
		if pdf != nil || err == nil || !strings.Contains(err.Error(), `band "detail" is taller than the printable page area`) {
			t.Fatalf("Generate returned %d bytes and error %v, want nil PDF and an oversized band error", len(pdf), err)
		}
	})

	t.Run("exact fit on each page", func(t *testing.T) {
		pdf, err := qfreportpdf.Generate([]byte(fmt.Sprintf(template, 70)), data)
		if err != nil {
			t.Fatal(err)
		}
		text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
		pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
		for i := range pages {
			pages[i] = strings.TrimSpace(pages[i])
		}
		want := []string{"first", "second"}
		if !slices.Equal(pages, want) {
			t.Fatalf("pages = %q, want %q", pages, want)
		}
	})
}

func generateBarcode(kind, content string) ([]byte, error) {
	const template = `{
		"page":{"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,
			"margin":{"top":15,"right":15,"bottom":15,"left":15}},
		"fonts":{},
		"dataSources":{"rows":{"kind":"table","columns":[{"name":"value","type":"string"}]}},
		"bands":[{"id":"barcodes","kind":"title","height":20,"elements":[
			{"id":"code","name":"Code","type":"barcode","rect":{"x":0,"y":0,"w":48,"h":12},
				"style":{},"barcodeType":%q,"text":%q}
		]}]
	}`
	return qfreportpdf.Generate([]byte(fmt.Sprintf(template, kind, content)), []byte(`{"rows":[]}`))
}

func TestGenerateBarcodeTypeAndCheckDigit(t *testing.T) {
	for _, tc := range []struct{ kind, content string }{
		{"EAN13", "1234567"},
		{"EAN8", "400638133393"},
		{"UPC", "4006381333931"},
		{"EAN2", "12345"},
		{"EAN5", "12"},
		{"ITF-14", "1234"},
		{"ITF-14", "12345678901239"},
		{"MSI", "+123"},
	} {
		t.Run(tc.kind+"_"+tc.content, func(t *testing.T) {
			pdf, err := generateBarcode(tc.kind, tc.content)
			if pdf != nil || err == nil || !strings.Contains(err.Error(), "encode "+tc.kind+" barcode:") {
				t.Fatalf("Generate returned %d bytes and error %v, want nil PDF and a barcode encoding error", len(pdf), err)
			}
		})
	}

	t.Run("ITF-14 calculates the check digit", func(t *testing.T) {
		want, err := generateBarcode("ITF-14", "12345678901231")
		if err != nil {
			t.Fatal(err)
		}
		got, err := generateBarcode("ITF-14", "1234567890123")
		if err != nil {
			t.Fatal(err)
		}
		comparePDF(t, want, got)
	})

	t.Run("20-digit MSI", func(t *testing.T) {
		pdf, err := generateBarcode("MSI", "12345678901234567890")
		if err != nil || len(pdf) == 0 {
			t.Fatalf("Generate returned %d bytes and %v for a 20-digit MSI value", len(pdf), err)
		}
	})
}

func TestGenerateBarcodeSymbols(t *testing.T) {
	t.Run("EAN-8 decoded digits", func(t *testing.T) {
		pdf, err := generateBarcode("EAN8", "2000032")
		if err != nil {
			t.Fatal(err)
		}
		widths := barcodeWidths(t, pdf)
		// GS1 General Specifications §5.2. Each half has four digits of four runs each.
		if len(widths) != 43 || widths[:3] != "111" || widths[19:24] != "11111" || widths[40:] != "111" {
			t.Fatalf("invalid EAN-8 length or guard bars in %q", widths)
		}
		patterns := []string{"3211", "2221", "2122", "1411", "1132", "1231", "1114", "1312", "1213", "3112"}
		var digits strings.Builder
		data := widths[3:19] + widths[24:40]
		for i := 0; i < len(data); i += 4 {
			pattern := data[i : i+4]
			digit := slices.Index(patterns, pattern)
			if digit < 0 {
				t.Fatalf("unknown EAN-8 digit pattern %q", pattern)
			}
			digits.WriteByte('0' + byte(digit))
		}
		if got := digits.String(); got != "20000325" {
			t.Fatalf("decoded EAN-8 = %q, want 20000325 including the check digit", got)
		}
	})

}

// barcodeWidths reads alternating bars and spaces in modules from the single barcode in a PDF.
func barcodeWidths(t *testing.T, pdf []byte) string {
	t.Helper()
	prefix := filepath.Join(t.TempDir(), "barcode")
	poppler(t, pdf, "pdfimages", "-png", "-", prefix)
	img, err := png.Decode(bytes.NewReader(readFixture(t, prefix+"-000.png")))
	if err != nil {
		t.Fatal(err)
	}
	bounds := img.Bounds()
	y := bounds.Min.Y + bounds.Dy()/2
	var runs []int
	var lastBlack bool
	for x := bounds.Min.X; x < bounds.Max.X; x++ {
		r, _, _, _ := img.At(x, y).RGBA()
		black := r < 0x8000
		if black != lastBlack {
			runs = append(runs, 0)
			lastBlack = black
		}
		if len(runs) > 0 {
			runs[len(runs)-1]++
		}
	}
	if len(runs) == 0 {
		t.Fatal("barcode image has no bars")
	}
	if !lastBlack {
		runs = runs[:len(runs)-1]
	}
	unit := slices.Min(runs)
	var widths strings.Builder
	for _, run := range runs {
		if run%unit != 0 || run/unit > 4 {
			t.Fatalf("unexpected bar or space width %d for a %d-pixel module", run, unit)
		}
		widths.WriteByte('0' + byte(run/unit))
	}
	return widths.String()
}

func TestGenerateUnicodeText(t *testing.T) {
	const template = `{
		"page":{"size":"A4","orientation":"portrait","unit":"mm","width":210,"height":297,
			"margin":{"top":15,"right":15,"bottom":15,"left":15}},
		"defaults":%s,
		"fonts":%s,
		"dataSources":{"people":{"kind":"table","columns":[{"name":"name","type":"string"}]}},
		"bands":[{"id":"title","kind":"title","height":20,"elements":[
			{"id":"name","name":"Name","type":"text","rect":{"x":0,"y":0,"w":80,"h":12},
				"style":{"font":"Helvetica","bold":true},"text":"[people.name]"}
		]}]
	}`
	const name = "Őri Gyűjtő"
	generate := func(defaults, fonts, text string) ([]byte, error) {
		data := []byte(fmt.Sprintf(`{"people":[{"name":%q}]}`, text))
		return qfreportpdf.Generate([]byte(fmt.Sprintf(template, defaults, fonts)), data)
	}

	for _, tc := range []struct{ name, defaults, fontType string }{
		{"omitted mode", `{}`, "CID TrueType"},
		{"unicode mode", `{"textMode":"unicode"}`, "CID TrueType"},
		{"windows-1252 mode", `{"textMode":"windows-1252"}`, "WinAnsi"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf, err := generate(tc.defaults, "{}", "Plain text")
			if err != nil {
				t.Fatal(err)
			}
			fonts := poppler(t, pdf, "pdffonts", "-")
			if !strings.Contains(string(fonts), tc.fontType) {
				t.Fatalf("fonts = %s, want %s", fonts, tc.fontType)
			}
		})
	}

	t.Run("unicode name", func(t *testing.T) {
		pdf, err := generate("{}", "{}", name)
		if err != nil {
			t.Fatal(err)
		}
		text := poppler(t, pdf, "pdftotext", "-enc", "UTF-8", "-", "-")
		if got := strings.TrimSpace(string(text)); got != name {
			t.Fatalf("rendered name = %q, want %q", got, name)
		}
	})

	for _, tc := range []struct{ name, defaults, text, wantError string }{
		{"missing glyph", `{}`, "Őri 中", `render band "title" element "name": bundled Go font cannot render U+4E2D`},
		{"outside windows-1252", `{"textMode":"windows-1252"}`, name, `built-in font "Helvetica" cannot render U+0150`},
		{"invalid mode", `{"textMode":"utf-8"}`, name, "/defaults/textMode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf, err := generate(tc.defaults, "{}", tc.text)
			if pdf != nil || err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("Generate returned %d bytes and error %v, want nil PDF and %q", len(pdf), err, tc.wantError)
			}
		})
	}

	font := "data:font/ttf;base64," + base64.StdEncoding.EncodeToString(goregular.TTF)
	fonts := fmt.Sprintf(`{"Helvetica":{"url":%q}}`, font)
	t.Run("embedded TrueType font", func(t *testing.T) {
		pdf, err := generate(`{"textMode":"windows-1252"}`, fonts, name)
		if err != nil {
			t.Fatal(err)
		}
		text := poppler(t, pdf, "pdftotext", "-enc", "UTF-8", "-", "-")
		if got := strings.TrimSpace(string(text)); got != name {
			t.Fatalf("rendered name = %q, want %q", got, name)
		}
	})

	t.Run("embedded font missing check mark", func(t *testing.T) {
		pdf, err := generate("{}", fonts, "Verified ✓")
		if pdf != nil || err == nil || !strings.Contains(err.Error(), `band "title" element "name"`) || !strings.Contains(err.Error(), "U+2713") {
			t.Fatalf("Generate returned %d bytes and %v, want nil PDF and an error identifying the field and missing U+2713", len(pdf), err)
		}
	})

	t.Run("page total glyph", func(t *testing.T) {
		render := func(text string) []byte {
			t.Helper()
			layout := strings.Replace(fmt.Sprintf(template, "{}", "{}"), "[people.name]", text, 1)
			pdf, err := qfreportpdf.Generate([]byte(layout), []byte(`{"people":[]}`))
			if err != nil {
				t.Fatal(err)
			}
			return renderPage(t, pdf, "1").Pix
		}
		if !bytes.Equal(render("Total [PAGETOTAL()]"), render("Total 1")) {
			t.Fatal("the rendered page total should match the literal digit")
		}
	})
}

func TestGenerateRasterSizeAcrossPageUnits(t *testing.T) {
	const template = `{
		"page":{"size":"custom","orientation":"landscape","unit":%q,"width":%.6f,"height":%.6f,
			"margin":{"top":0,"right":0,"bottom":0,"left":0}},
		"fonts":{},
		"dataSources":{"rows":{"kind":"table","columns":[{"name":"value","type":"string"}]}},
		"bands":[{"id":"assets","kind":"title","height":%.6f,"elements":[
			{"id":"svg","name":"SVG","type":"image","rect":{"x":0,"y":0,"w":%.6f,"h":%.6f},
				"style":{},"image":{"mime":"image/svg+xml","data":%q}},
			{"id":"ean","name":"EAN","type":"barcode","rect":{"x":%.6f,"y":0,"w":%.6f,"h":%.6f},
				"style":{},"barcodeType":"EAN13","text":"4006381333931"}
		]}]
	}`
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 40 12"><rect width="40" height="12" fill="#334455"/></svg>`
	imageData := base64.StdEncoding.EncodeToString([]byte(svg))
	for _, tc := range []struct {
		unit  string
		scale float64
	}{
		{"mm", 1},
		{"inch", 1.0 / 25.4},
		{"px", 96.0 / 25.4},
	} {
		t.Run(tc.unit, func(t *testing.T) {
			s := tc.scale
			layout := fmt.Sprintf(template, tc.unit, 152.4*s, 101.6*s, 30*s, 40*s, 12*s, imageData, 45*s, 40*s, 12*s)
			pdf, err := qfreportpdf.Generate([]byte(layout), []byte(`{"rows":[]}`))
			if err != nil {
				t.Fatal(err)
			}
			list := poppler(t, pdf, "pdfimages", "-list", "-")
			var sizes [][2]string
			for line := range strings.SplitSeq(string(list), "\n") {
				fields := strings.Fields(line)
				if len(fields) >= 5 && fields[2] == "image" {
					sizes = append(sizes, [2]string{fields[3], fields[4]})
				}
			}
			want := [][2]string{{"160", "48"}, {"320", "96"}}
			if !slices.Equal(sizes, want) {
				t.Fatalf("raster dimensions = %v, want %v", sizes, want)
			}
		})
	}
}

func TestGenerateTextFitting(t *testing.T) {
	template := []byte(`{
		"page":{"size":"custom","orientation":"landscape","unit":"mm","width":100,"height":70,
			"margin":{"top":10,"right":10,"bottom":10,"left":10}},
		"fonts":{},
		"dataSources":{"rows":{"kind":"table","columns":[{"name":"label","type":"string"}]}},
		"bands":[
			{"id":"detail","kind":"detail","height":30,"dataSource":"rows","elements":[
				{"id":"label","name":"Label","type":"text","rect":{"x":0,"y":0,"w":22,"h":8},
					"autoSize":true,"wordWrap":false,"style":{"size":14},"text":"[rows.label]"}]},
			{"id":"footer","kind":"pageFooter","height":20,"elements":[
				{"id":"total","name":"Total pages","type":"text","rect":{"x":0,"y":0,"w":4,"h":19},
					"wordWrap":true,"style":{"size":10},"binding":"[PAGETOTAL()]"}]}
		]
	}`)
	data := []byte(`{"rows":[{"label":"A long order reference"},{"label":"Another long reference"}]}`)
	pdf, err := qfreportpdf.Generate(template, data)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("autoSize fits box width", func(t *testing.T) {
		var doc struct {
			Words []struct {
				Text string  `xml:",chardata"`
				XMax float64 `xml:"xMax,attr"`
			} `xml:"body>doc>page>word"`
		}
		if err := xml.Unmarshal(poppler(t, pdf, "pdftotext", "-bbox", "-", "-"), &doc); err != nil {
			t.Fatal(err)
		}
		const rightEdge = (10.0 + 22.0) * 72 / 25.4
		for _, word := range doc.Words {
			if word.XMax > rightEdge {
				t.Errorf("word %q ends at %.2f pt, past the box edge at %.2f pt", word.Text, word.XMax, rightEdge)
			}
		}
	})

	t.Run("wrapped final page total", func(t *testing.T) {
		text := poppler(t, pdf, "pdftotext", "-layout", "-", "-")
		pages := strings.Split(strings.TrimSuffix(string(text), "\f"), "\f")
		for i, page := range pages {
			pages[i] = strings.Join(strings.Fields(page), " ")
		}
		want := []string{"A long order reference 2", "Another long reference 2"}
		if !slices.Equal(pages, want) {
			t.Fatalf("pages = %q, want %q", pages, want)
		}
	})

	t.Run("text cannot fit at minimum size", func(t *testing.T) {
		narrow := bytes.Replace(template, []byte(`"w":22`), []byte(`"w":2`), 1)
		pdf, err := qfreportpdf.Generate(narrow, data)
		if pdf != nil || err == nil || !strings.Contains(err.Error(), `render band "detail" element "label": text does not fit its box at 4 pt`) {
			t.Fatalf("Generate returned %d bytes and %v, want a contextual text fitting error", len(pdf), err)
		}
	})
}

// generateDrawing places the supplied elements on a single page with no margins.
func generateDrawing(elements ...string) ([]byte, error) {
	const template = `{
		"page":{"size":"custom","orientation":"landscape","unit":"mm","width":100,"height":80,
			"margin":{"top":0,"right":0,"bottom":0,"left":0}},
		"fonts":{},"dataSources":{"rows":{"kind":"table","columns":[{"name":"value","type":"string"}]}},
		"bands":[{"id":"drawing","kind":"title","height":60,"elements":[%s]}]
	}`
	return qfreportpdf.Generate([]byte(fmt.Sprintf(template, strings.Join(elements, ","))), []byte(`{"rows":[]}`))
}

func TestGenerateSVG(t *testing.T) {
	asset := func(svg string, width, height int, proportional bool) string {
		return fmt.Sprintf(`{"id":"art","name":"Art","type":"image","rect":{"x":0,"y":0,"w":%d,"h":%d},
			"style":{},"proportionalScaling":%t,"image":{"mime":"image/svg+xml","data":%q}}`,
			width, height, proportional, base64.StdEncoding.EncodeToString([]byte(svg)))
	}
	t.Run("viewBox origin", func(t *testing.T) {
		const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="%d %d 10 10"><rect x="%d" y="%d" width="10" height="10"/></svg>`
		for _, proportional := range []bool{true, false} {
			render := func(x, y int) []byte {
				t.Helper()
				pdf, err := generateDrawing(asset(fmt.Sprintf(svg, x, y, x, y), 40, 20, proportional))
				if err != nil {
					t.Fatal(err)
				}
				page := renderPage(t, pdf, "1")
				if page.RGBAAt(100, 50).R != 0 {
					t.Fatalf("viewBox origin (%d,%d), proportional %t: rectangle missing from center", x, y, proportional)
				}
				if white := page.RGBAAt(20, 50).R == 255; white != proportional {
					t.Fatalf("viewBox origin (%d,%d), proportional %t: unexpected left margin", x, y, proportional)
				}
				return page.Pix
			}
			if !bytes.Equal(render(0, 0), render(20, -10)) {
				t.Fatalf("shifting the artwork with its viewBox changed the rendered page, proportional %t", proportional)
			}
		}
	})
	for _, tc := range []struct{ name, drawing string }{
		{"text", `<text x="1" y="7">OK</text>`},
		{"text referenced from defs", `<defs><text id="label" x="1" y="7">OK</text></defs><use href="#label"/>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">` + tc.drawing + `</svg>`
			pdf, err := generateDrawing(asset(svg, 20, 20, true))
			if pdf != nil || err == nil || !strings.Contains(err.Error(), `band "drawing" element "art"`) ||
				!strings.Contains(err.Error(), "text") {
				t.Fatalf("Generate returned %d bytes and %v, want an error identifying the SVG text element", len(pdf), err)
			}
		})
	}
	t.Run("pixel budget", func(t *testing.T) {
		// Incomplete SVGs exercise the size boundary without allocating either canvas.
		pdf, err := generateDrawing(asset("<svg", 1025, 1024, true))
		if pdf != nil || err == nil || !strings.Contains(err.Error(), `band "drawing" element "art"`) ||
			!strings.Contains(err.Error(), "16777216 pixels") {
			t.Fatalf("Generate returned %d bytes and %v, want the SVG pixel limit before parsing", len(pdf), err)
		}
		// 8192 × 2048 pixels is exactly the permitted area.
		if _, err := generateDrawing(asset("<svg", 2048, 512, true)); err == nil || !strings.Contains(err.Error(), "parse SVG") {
			t.Fatalf("at the pixel limit, want the SVG parser to run, got %v", err)
		}
	})
}

func TestGenerateTransparentForeground(t *testing.T) {
	const label = `{"id":"label","name":"Label","type":"text","rect":{"x":3,"y":3,"w":50,"h":10},
		"style":{"fgColor":%q,"bgColor":"#ffee99","underline":true,"border":{"bottom":true,"color":"#0000ff"}},"text":%q}`
	const next = `{"id":"next","name":"Next","type":"text","rect":{"x":3,"y":15,"w":50,"h":8},"style":{},"text":"Visible"}`
	generate := func(color, text string) []byte {
		t.Helper()
		pdf, err := generateDrawing(fmt.Sprintf(label, color, text), next)
		if err != nil {
			t.Fatal(err)
		}
		return pdf
	}
	transparent := generate("transparent", "Approval")
	blank := generate("#000000", "[rows.value]")
	if !bytes.Equal(renderPage(t, transparent, "1").Pix, renderPage(t, blank, "1").Pix) {
		t.Fatal("transparent text should show only its background, border and the following label")
	}
	if text := poppler(t, transparent, "pdftotext", "-", "-"); !bytes.Contains(text, []byte("Approval")) {
		t.Fatal("transparent text should remain searchable")
	}
}

func TestGenerateDoubleVerticalLine(t *testing.T) {
	const line = `{"id":"rule","name":"Rule","type":"line","rect":{"x":0,"y":0,"w":40,"h":60},
		"style":{"strokeStyle":"double","strokeWidth":2},"points":{"x1":20,"y1":5,"x2":20,"y2":50}}`
	pdf, err := generateDrawing(line)
	if err != nil {
		t.Fatal(err)
	}
	page := renderPage(t, pdf, "1")
	strokes := 0
	wasDark := false
	for x := range page.Bounds().Dx() {
		dark := page.RGBAAt(x, page.Bounds().Dy()/2).R < 128
		if dark && !wasDark {
			strokes++
		}
		wasDark = dark
	}
	if strokes != 2 {
		t.Fatalf("horizontal scan across a double vertical line found %d strokes, want 2", strokes)
	}
}
