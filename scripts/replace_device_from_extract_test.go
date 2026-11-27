package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestReadExtractPreservesAttendanceValuesWithoutEvaluatingFormulas(t *testing.T) {
	f := excelize.NewFile()
	t.Cleanup(func() { _ = f.Close() })
	for cell, values := range map[string][]interface{}{
		"A1": {"ID", "Nome", "DataOra", "Stato", "Nota"},
		"A2": {"10", "Persona di prova", "2026-11-19 08:15:00", "ENTRATA"},
		"A4": {"10", "Persona di prova", "2026-11-19 17:15:00", "USCITA"},
	} {
		if err := f.SetSheetRow("Sheet1", cell, &values); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.SetCellFormula("Sheet1", "E2", "MUNIT(1E+18)"); err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "extract.xlsx")
	if err := f.SaveAs(filename); err != nil {
		t.Fatal(err)
	}
	loc := time.FixedZone("test", 3600)
	rows, err := readExtractRows(filename, loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].EmployeeID != 10 || rows[0].LegacyAction != "In" || rows[1].LegacyAction != "Out" {
		t.Fatalf("attendance values changed: %+v", rows)
	}
	want := time.Date(2026, 11, 19, 8, 15, 0, 0, loc)
	if !rows[0].Timestamp.Equal(want) || rows[0].EmployeeName != "Persona di prova" {
		t.Fatalf("identity or timestamp changed: %+v", rows[0])
	}
}

func TestReadExtractRejectsInvalidWorkbook(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "invalid.xlsx")
	if err := os.WriteFile(filename, []byte("not a workbook"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readExtractRows(filename, time.UTC); err == nil {
		t.Fatal("invalid workbook accepted")
	}
}
