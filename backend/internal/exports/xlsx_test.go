package exports

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"strings"
	"testing"

	"yanmingtong/backend/internal/core"
)

func TestLiteralAndDecimalCells(t *testing.T) {
	const large = "999999999999999999.1234"
	labels := []string{"=SUM(1,2)", "  +1", "-1", "\t@求和", `</t><f>1+1</f><t>`}
	info := [][]string{{"范围", "当前身份"}}
	data, _, err := workbook("收款", []column{text("公司"), number("金额"), number("现金差额")}, info, func(s *worksheet) error {
		for _, label := range labels {
			if err := s.row([]string{label, large, "-123.45"}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := z.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	var sheet struct {
		Rows []struct {
			Cells []struct {
				Type    string  `xml:"t,attr"`
				Formula *string `xml:"f"`
				Text    string  `xml:"is>t"`
				Number  string  `xml:"v"`
			} `xml:"c"`
		} `xml:"sheetData>row"`
	}
	if err := xml.NewDecoder(file).Decode(&sheet); err != nil {
		t.Fatal(err)
	}
	if len(sheet.Rows) != len(labels)+1 {
		t.Fatal("missing exported rows")
	}
	for i, label := range labels {
		cells := sheet.Rows[i+1].Cells
		if len(cells) != 3 || cells[0].Type != "inlineStr" || cells[0].Text != label || cells[0].Formula != nil ||
			cells[1].Type != "inlineStr" || cells[1].Text != large || cells[2].Type != "n" || cells[2].Number != "-123.45" {
			t.Fatalf("formula-like text or exact decimal lost: %+v", cells)
		}
	}
}

func TestRejectOversizedCellWithoutPartialFile(t *testing.T) {
	data, _, err := workbook("学生名单", []column{text("姓名")}, nil, func(s *worksheet) error {
		return s.row([]string{strings.Repeat("生", 32768)})
	})
	var problem *core.Problem
	if len(data) != 0 || !errors.As(err, &problem) || problem.Code != "cell_too_long" {
		t.Fatalf("expected a rejected export, got bytes=%d error=%v", len(data), err)
	}
}
