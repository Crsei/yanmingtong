package httpapi

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"mime/multipart"
	"testing"

	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/core"
)

type importFormPart struct {
	field, filename string
	data            []byte
}

func importMultipart(t *testing.T, parts ...importFormPart) *multipart.Reader {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for _, p := range parts {
		var part io.Writer
		var err error
		if p.filename == "" {
			part, err = w.CreateFormField(p.field)
		} else {
			part, err = w.CreateFormFile(p.field, p.filename)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(p.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return multipart.NewReader(&body, w.Boundary())
}

func TestImportFormZIP(t *testing.T) {
	book := importFormPart{"workbook", "表.xlsx", []byte("workbook")}
	proof := importFormPart{"attachment", "凭证.pdf", []byte("%PDF-1.7\n%%EOF")}
	all := importFormPart{"scope", "", []byte("all")}
	roster := importFormPart{"scope", "", []byte("roster")}
	digest := importFormPart{"digest", "", []byte("receipt")}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range []importFormPart{book, proof} {
		part, err := zw.Create("材料/" + f.filename)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = part.Write(f.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	bundle := importFormPart{"workbook", "导入.ZiP", buf.Bytes()}
	for _, parts := range [][]importFormPart{{all, digest, bundle}, {bundle, digest, all}} {
		in, err := readImportForm(importMultipart(t, parts...))
		if err != nil || in.Scope != "all" || in.Digest != "receipt" || in.Archive != sha256.Sum256(bundle.data) ||
			!bytes.Equal(in.Workbook, book.data) || len(in.Attachments) != 1 || !bytes.Equal(in.Attachments[proof.filename], proof.data) {
			t.Fatalf("invalid bundled input: %+v, %v", in, err)
		}
	}
	in, err := readImportForm(importMultipart(t, bundle, roster))
	if err != nil || in.Scope != "roster" || !bytes.Equal(in.Workbook, book.data) || in.Archive != sha256.Sum256(bundle.data) || len(in.Attachments) != 0 {
		t.Fatalf("roster input did not discard only the attachments: %+v, %v", in, err)
	}
	for _, tc := range []struct {
		name  string
		parts []importFormPart
	}{
		{"loose before archive", []importFormPart{proof, all, bundle}},
		{"loose after archive", []importFormPart{bundle, proof, all}},
		{"loose with roster", []importFormPart{proof, book, roster}},
		{"duplicate workbook", []importFormPart{book, bundle, all}},
		{"duplicate scope", []importFormPart{roster, bundle, all}},
		{"missing scope", []importFormPart{bundle}},
		{"damaged archive", []importFormPart{all, {"workbook", "坏.zip", book.data}}},
		{"unsupported extension", []importFormPart{all, {"workbook", "表.xls", bundle.data}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := readImportForm(importMultipart(t, tc.parts...))
			var p *core.Problem
			if !errors.As(err, &p) || p.Status != 422 || p.Code != "invalid_input" {
				t.Fatalf("got %v, want invalid input", err)
			}
		})
	}

	// An oversized declared attachment must be rejected before inflation.
	central := bytes.LastIndex(bundle.data, []byte("PK\x01\x02"))
	binary.LittleEndian.PutUint32(bundle.data[central+24:], batch.EntryMaxAttachmentBytes+1)
	_, err = readImportForm(importMultipart(t, bundle, roster))
	var p *core.Problem
	if !errors.As(err, &p) || p.Status != 413 || p.Code != "body_too_large" {
		t.Fatalf("got %v, want size error", err)
	}
}

func TestImportFormLargeXLSX(t *testing.T) {
	book := importFormPart{"workbook", "表.XLSX", bytes.Repeat([]byte{'x'}, 4<<20+1)}
	proof := importFormPart{"attachment", "凭证.pdf", []byte("%PDF-1.7\n%%EOF")}
	in, err := readImportForm(importMultipart(t, proof, book, importFormPart{"scope", "", []byte("lessons")}))
	if err != nil || !bytes.Equal(in.Workbook, book.data) || !bytes.Equal(in.Attachments[proof.filename], proof.data) || in.Archive != ([32]byte{}) {
		t.Fatalf("failed to accept large standalone workbook with separate evidence: %v", err)
	}
}
