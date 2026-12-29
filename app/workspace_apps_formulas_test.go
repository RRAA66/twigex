// Copyright (c) 2022 Twigex, SIA.
// SPDX-License-Identifier: AGPL-3.0-only

package app

import (
	"context"
	"encoding/json"
	"maps"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/twigex/twigex/model"
)

func formula(name string, args ...map[string]interface{}) map[string]interface{} {
	list := make([]interface{}, len(args))
	for i, a := range args {
		list[i] = a
	}

	return map[string]interface{}{"name": name, "args": list}
}

func fieldArg(name string) map[string]interface{} {
	return map[string]interface{}{"type": "field", "value": name}
}

func constArg(value string) map[string]interface{} {
	return map[string]interface{}{"type": "const", "value": value}
}

func TestAppCalculation(t *testing.T) {
	answers := map[string]interface{}{"qty": "2", "price": "10,5", "note": "  a  b ", "empty": ""}

	cases := []struct {
		name    string
		formula interface{}
		want    string
		ok      bool
	}{
		{"sum of fields", formula("SUM", fieldArg("qty"), fieldArg("price")), "12.5", true},
		{"product of fields", formula("PRODUCT", fieldArg("qty"), fieldArg("price")), "21", true},
		{"min of no numbers", formula("MIN", fieldArg("empty")), "", true},
		{"sum of no numbers", formula("SUM", fieldArg("empty")), "0", true},
		{"aggregate over no fields is typed in the grid", formula("SUM"), "", false},
		{"round half up", formula("ROUND", constArg("2.345"), constArg("2")), "2.35", true},
		{"round a negative half away from zero", formula("ROUND", constArg("-2.5")), "-3", true},
		{"round a half by its written digits", formula("ROUND", constArg("1.005"), constArg("2")), "1.01", true},
		{"round up away from zero", formula("ROUNDUP", constArg("-1.11"), constArg("1")), "-1.2", true},
		{"round up without float noise", formula("ROUNDUP", constArg("0.07"), constArg("2")), "0.07", true},
		{"round down toward zero", formula("ROUNDDOWN", constArg("-1.19"), constArg("1")), "-1.1", true},
		{"tax total", formula("TAX_TOTAL", constArg("2"), constArg("100"), constArg("20")), "240", true},
		{"tax total of 3.50 at 21% is 4.24", formula("TAX_TOTAL", constArg("1"), constArg("3.50"), constArg("21")), "4.24", true},
		{"tax amount of 3.50 at 21% is 0.74", formula("TAX_AMOUNT", constArg("1"), constArg("3.50"), constArg("21")), "0.74", true},
		{"if", formula("IF", fieldArg("empty"), constArg("yes"), constArg("no")), "no", true},
		{"concatenate", formula("CONCATENATE", fieldArg("qty"), constArg("'x'")), "2x", true},
		{"trim", formula("TRIM", fieldArg("note")), "a b", true},
		{"left of a missing count", formula("LEFT", constArg("abc")), "a", true},
		{"expression naming no field of the section", map[string]interface{}{"type": "expression", "source": "[qty] * 2"}, "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := appCalculation(tc.formula, nil, answers)
			if got != tc.want || ok != tc.ok {
				t.Errorf("got %q, %v; want %q, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func inRiga(t *testing.T) {
	riga, err := time.LoadLocation("Europe/Riga")
	if err != nil {
		t.Fatalf("load timezone: %v", err)
	}

	was := time.Local
	time.Local = riga
	t.Cleanup(func() { time.Local = was })
}

func TestAppCalculationWorksDateFunctionsOut(t *testing.T) {
	inRiga(t)

	answers := map[string]interface{}{"start": "2026-03-28", "end": "2026-03-30", "stamp": "2026-10-25T01:30"}
	days := constArg(`"D"`)

	cases := []struct {
		name    string
		formula interface{}
		want    string
	}{
		{"days over the spring clock change", formula("DATEDIF", fieldArg("start"), fieldArg("end"), days), "2"},
		{"days over the autumn clock change", formula("DATEDIF", constArg("2026-10-24"), constArg("2026-10-26"), days), "2"},
		{"a day and a half over the autumn change is one day", formula("DATEDIF", fieldArg("stamp"), constArg("2026-10-26T01:30"), days), "1"},
		{"days backwards", formula("DATEDIF", constArg("2026-04-01"), constArg("2026-03-01"), days), "-31"},
		{"months", formula("DATEDIF", constArg("2026-01-31"), constArg("2026-03-30"), constArg(`"M"`)), "1"},
		{"years", formula("DATEDIF", constArg("2020-06-02"), constArg("2026-06-01"), constArg(`"Y"`)), "5"},
		{"year", formula("YEAR", fieldArg("start")), "2026"},
		{"month", formula("MONTH", fieldArg("start")), "3"},
		{"day", formula("DAY", fieldArg("end")), "30"},
		{"weekday from Sunday", formula("WEEKDAY", constArg("2026-03-29")), "1"},
		{"weekday from Monday", formula("WEEKDAY", constArg("2026-03-29"), constArg("2")), "7"},
		{"date", formula("DATE", constArg("2026"), constArg("3"), constArg("29")), "2026-03-29"},
		{"no date", formula("YEAR", constArg("nonsense")), ""},
		{"no value", formula("DATEDIF", fieldArg("missing"), fieldArg("end"), days), ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := appCalculation(tc.formula, nil, answers)
			if got != tc.want || !ok {
				t.Errorf("got %q, %v; want %q, true", got, ok, tc.want)
			}
		})
	}

	today, _ := appCalculation(formula("TODAY"), nil, answers)
	if want := time.Now().In(time.Local).Format(time.DateOnly); today != want {
		t.Errorf("TODAY = %q, want %q", today, want)
	}

	if now, _ := appCalculation(formula("NOW"), nil, answers); len(now) != len("2006-01-02 15:04") && len(now) != len(time.DateOnly) {
		t.Errorf("NOW = %q, want a day or a day and time", now)
	}
}

// The vectors are shared with frontend/src/utils/projects/__tests__/selectVectors.spec.js.
func TestAppCalculationReadsASelectFieldByItsOptionName(t *testing.T) {
	raw, err := os.ReadFile("testdata/select_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name    string                       `json:"name"`
		Source  string                       `json:"source"`
		Fields  map[string]interface{}       `json:"fields"`
		Options map[string]map[string]string `json:"options"`
		Want    string                       `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			s := &appSubmitSection{optionName: func(linkedID, id string) (string, bool) {
				name, ok := v.Options[strings.TrimPrefix(linkedID, "options-")][id]
				return name, ok
			}}
			for name := range v.Fields {
				f := model.WorkspaceAppSectionField{HeaderName: name, FieldType: "text"}
				if _, isSelect := v.Options[name]; isSelect {
					f.FieldType, f.LinkedID, f.SingleSelect = "single select", "options-"+name, true
				}
				s.Fields = append(s.Fields, f)
			}

			got, ok := appCalculation(map[string]interface{}{"type": "expression", "source": v.Source}, s.Fields, s.calculationInput(v.Fields))
			if !ok || got != v.Want {
				t.Errorf("got %q, %v; want %q", got, ok, v.Want)
			}
		})
	}
}

// A number is worked out as it is stored, so the saved calculation matches
// the one the grid shows from the stored values.
func TestAppCalculationUsesNumbersAsStored(t *testing.T) {
	s := &appSubmitSection{WorkspaceAppSection: model.WorkspaceAppSection{Fields: []model.WorkspaceAppSectionField{
		{HeaderName: "price", FieldType: "decimal"},
		{HeaderName: "qty", FieldType: "number"},
	}}}
	answers := map[string]interface{}{"price": "2.675", "qty": "2.5"}

	got, ok := appCalculation(map[string]interface{}{"type": "expression", "source": "[price] * [qty]"}, s.Fields, s.calculationInput(answers))
	if n, err := strconv.ParseFloat(got, 64); !ok || err != nil || math.Round(n*100) != 804 {
		t.Errorf("got %q, %v; want 8.04 from the stored 2.68 and 3", got, ok)
	}
	if answers["price"] != "2.675" {
		t.Errorf("the answer itself changed to %v", answers["price"])
	}
}

// A form's Advanced calculation is worked out for the submissions export
// with the same evaluator the app uses, reading the row's columns.
func TestFormCalculationWorksOutAnAdvancedFormula(t *testing.T) {
	row := calculationRow(map[string]any{"qty": float64(3), "price": "2.50", "client": []model.LinkedItem{{ID: "c1", Name: "Nord"}}, "day": "2026-11-30", "days": float64(30)})
	cases := []struct{ source, want string }{
		{"[qty] * [price]", "7.5"},
		{"[price] / [qty]", "0.83"},
		{`"1.239" & ""`, "1.239"},
		{`[client] & " order"`, "Nord order"},
		{"[missing] * 2", ""},
		{"[day] + [days]", "30.12.2026"},
	}
	for _, tc := range cases {
		spec := &model.FormulaSpec{Type: "expression", Source: tc.source}
		if got := formCalculation(spec, row, time.UTC, time.Now()); got != tc.want {
			t.Errorf("%s = %q, want %q", tc.source, got, tc.want)
		}
	}
}

// The same inputs and outputs are checked by SUBTRACT_DIVIDE_VECTORS in
// frontend/src/utils/projects/__tests__/formulas.spec.js and by
// TestSimpleSubtractDivide, so the page and both server paths agree.
func TestAppCalculationSubtractsAndDivides(t *testing.T) {
	cases := []struct {
		fn     string
		values []interface{}
		want   string
	}{
		{"SUBTRACT", []interface{}{10.0, 3.0, 2.0}, "5"},
		{"SUBTRACT", []interface{}{10.0}, "10"},
		{"SUBTRACT", []interface{}{"10", "2.5"}, "7.5"},
		{"SUBTRACT", []interface{}{10.0, "", 4.0}, "6"},
		{"SUBTRACT", []interface{}{"", 10.0, 4.0}, "6"},
		{"SUBTRACT", []interface{}{"", ""}, ""},
		{"SUBTRACT", []interface{}{}, ""},
		{"DIVIDE", []interface{}{20.0, 4.0, 5.0}, "1"},
		{"DIVIDE", []interface{}{10.0, 4.0}, "2.5"},
		{"DIVIDE", []interface{}{10.0}, "10"},
		{"DIVIDE", []interface{}{10.0, 0.0}, ""},
		{"DIVIDE", []interface{}{10.0, 2.0, 0.0}, ""},
		{"DIVIDE", []interface{}{0.0, 5.0}, "0"},
		{"DIVIDE", []interface{}{10.0, ""}, ""},
		{"DIVIDE", []interface{}{"", 5.0}, ""},
		{"DIVIDE", []interface{}{}, ""},
	}

	for _, tc := range cases {
		answers := map[string]interface{}{}
		args := make([]map[string]interface{}, len(tc.values))
		for i, v := range tc.values {
			name := "f" + strconv.Itoa(i)
			answers[name] = v
			args[i] = fieldArg(name)
		}

		got, ok := appCalculation(formula(tc.fn, args...), nil, answers)
		if got != tc.want || !ok {
			t.Errorf("%s of %v: got %q, %v; want %q, true", tc.fn, tc.values, got, ok, tc.want)
		}
	}
}

func TestDecimalAmountsCountsASubtractionAndADivision(t *testing.T) {
	args := []interface{}{fieldArg("price"), fieldArg("price")}
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "price", FieldType: "decimal"},
		{HeaderName: "left", FieldType: "calculations", Formula: map[string]interface{}{"name": "SUBTRACT", "args": args}},
		{HeaderName: "share", FieldType: "calculations", Formula: map[string]interface{}{"name": "DIVIDE", "args": args}},
	}

	got := decimalAmounts(fields)
	if !got["left"] || !got["share"] || len(got) != 2 {
		t.Errorf("got %v, want left and share", got)
	}
}

// A rollup that sums, averages or picks a number prints with two decimals,
// as the grid and the app page show it; a count stays whole.
func TestDecimalAmountsCountsARollupOfNumbers(t *testing.T) {
	rollup := func(op string) map[string]interface{} {
		return map[string]interface{}{"type": "rollup", "args": []interface{}{
			map[string]interface{}{"type": "table", "value": "t-lines"}, map[string]interface{}{"type": "link", "value": "invoice"},
			map[string]interface{}{"type": "source", "value": "amount"}, map[string]interface{}{"type": "op", "value": op},
		}}
	}
	fields := []model.WorkspaceAppSectionField{
		{HeaderName: "total", FieldType: "calculations", Formula: rollup("SUM")},
		{HeaderName: "biggest", FieldType: "calculations", Formula: rollup("MAX")},
		{HeaderName: "lines", FieldType: "calculations", Formula: rollup("COUNT")},
		{HeaderName: "region", FieldType: "calculations", Formula: rollup("LOOKUP")},
	}

	got := decimalAmounts(fields)
	if !got["total"] || !got["biggest"] || len(got) != 2 {
		t.Errorf("got %v, want total and biggest", got)
	}

	if text := csvFieldText(fields[0], "2.5", "02.01.2006", got["total"]); text != "2.50" {
		t.Errorf("total = %q, want 2.50", text)
	}
}

// The vectors are shared with frontend/src/utils/projects/__tests__/simpleCalcVectors.spec.js.
func TestAppCalculationWorksTheDateAndJoinFunctionsOutAsAdvancedDoes(t *testing.T) {
	inRiga(t)

	raw, err := os.ReadFile("testdata/simple_calc_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name    string                 `json:"name"`
		Formula map[string]interface{} `json:"formula"`
		Row     map[string]interface{} `json:"row"`
		Want    string                 `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			got, ok := appCalculation(v.Formula, nil, v.Row)
			if !ok || got != v.Want {
				t.Errorf("got %q, %v; want %q, true", got, ok, v.Want)
			}
		})
	}
}

func TestFormCalculationWorksTheNewSimpleFunctionsOut(t *testing.T) {
	inRiga(t)

	row := map[string]any{"d": "2026-03-13", "a": "Ann", "b": "Bob"}
	cases := []struct {
		formula *model.FormulaSpec
		want    string
	}{
		{&model.FormulaSpec{Name: "WORKDAY", Args: []model.FormulaArg{{Type: "field", Value: "d"}, {Type: "const", Value: "1"}}}, "16.03.2026"},
		{&model.FormulaSpec{Name: "NETWORKDAYS", Args: []model.FormulaArg{{Type: "field", Value: "d"}, {Type: "field", Value: "d"}}}, "1"},
		{&model.FormulaSpec{Name: "JOIN", Args: []model.FormulaArg{{Type: "const", Value: ", "}, {Type: "field", Value: "a"}, {Type: "field", Value: "b"}}}, "Ann, Bob"},
	}

	for _, tc := range cases {
		if got := formCalculation(tc.formula, row, time.Local, time.Now()); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.formula.Name, got, tc.want)
		}
	}
}

func TestACalculatedFieldIsSortedAsTextWhenItJoinsFields(t *testing.T) {
	headers := []model.WorkspaceHeaders{
		{Name: "total", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Name: "SUM"}},
		{Name: "label", HeaderUsage: "calculations", Formula: &model.FormulaSpec{Name: "JOIN"}},
	}
	calculated := calculatedSet(headers)

	if !calculated("total") || calculated("label") {
		t.Errorf("total %v, label %v; want true, false", calculated("total"), calculated("label"))
	}
}

// A save stores what the grid shows, so the same vectors are worked out from
// a row as the database holds it, where Name and ID are its own columns.
func TestAStoredCalculationWorksTheVectorsOutAsTheGridDoes(t *testing.T) {
	inRiga(t)

	raw, err := os.ReadFile("testdata/simple_calc_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name    string            `json:"name"`
		Formula model.FormulaSpec `json:"formula"`
		Row     map[string]any    `json:"row"`
		Want    string            `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			fields := map[string]model.WorkspaceFieldData{"out": {FieldType: "calculations", Formula: &v.Formula}}
			for name := range v.Row {
				if model.SystemFieldData("t1", name) == nil {
					fields[name] = model.WorkspaceFieldData{FieldType: "text"}
				}
			}

			a := &App{}
			a.Store.Workspace = &fakeDocumentStore{meta: &model.TableHeaderMeta{Fields: fields}}

			row := maps.Clone(v.Row)
			row["out"] = nil
			got := documentRules{a}.Calculate(context.Background(), "t1", []map[string]any{row})

			if got[0]["out"] != v.Want {
				t.Errorf("stored %q, want %q", got[0]["out"], v.Want)
			}
		})
	}
}

// The grid reads a row's built-in columns as the API sends them; a save
// reads them as the database holds them, a day as a DATE and a moment as Unix
// seconds, and must store what the grid shows. The vectors are shared with
// frontend/src/utils/projects/__tests__/builtInColumnVectors.spec.js.
func TestAStoredCalculationReadsTheBuiltInColumnsAsTheGridDoes(t *testing.T) {
	inRiga(t)

	raw, err := os.ReadFile("testdata/built_in_column_vectors.json")
	if err != nil {
		t.Fatal(err)
	}

	var vectors []struct {
		Name    string            `json:"name"`
		Formula model.FormulaSpec `json:"formula"`
		Row     map[string]any    `json:"row"`
		Want    string            `json:"want"`
	}
	if err := json.Unmarshal(raw, &vectors); err != nil {
		t.Fatal(err)
	}

	a := &App{}
	for _, v := range vectors {
		t.Run(v.Name, func(t *testing.T) {
			a.Store.Workspace = &fakeDocumentStore{meta: &model.TableHeaderMeta{Fields: map[string]model.WorkspaceFieldData{
				"out": {FieldType: "calculations", Formula: &v.Formula},
			}}}

			row := map[string]any{"out": nil}
			for name, value := range v.Row {
				row[name] = storedBuiltIn(t, name, value)
			}

			got := documentRules{a}.Calculate(context.Background(), "t1", []map[string]any{row})
			if got[0]["out"] != v.Want {
				t.Errorf("stored %q, want %q", got[0]["out"], v.Want)
			}
		})
	}
}

// storedBuiltIn is a built-in column's value, as the API sends it, as the
// database driver reads it.
func storedBuiltIn(t *testing.T, name string, value any) any {
	t.Helper()

	text, ok := value.(string)
	if !ok {
		return value
	}

	switch name {
	case "start_date", "due_date":
		day, err := time.Parse(time.RFC3339, text)
		if err != nil {
			t.Fatal(err)
		}

		return day
	case "created_at", "updated_at":
		seconds, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatal(err)
		}

		return seconds
	}

	return text
}
