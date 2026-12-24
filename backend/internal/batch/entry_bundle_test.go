package batch

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"testing"
)

func TestEntryBundle(t *testing.T) {
	var pngData, jpegData bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 1, 1))
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(&jpegData, img, nil); err != nil {
		t.Fatal(err)
	}
	book := bytes.Repeat([]byte{'x'}, 4<<20+1)
	pdf := []byte("%PDF-1.7\n%%EOF")
	data := packedInputs(t,
		Input{Name: "资料/"}, Input{Name: "资料/.DS_Store"}, Input{Name: "Thumbs.db"},
		Input{Name: "__MACOSX/资料/._授课.XLSX", Data: []byte("AppleDouble")},
		Input{Name: "资料/截图/时间.PnG", Data: pngData.Bytes()},
		Input{Name: "资料/授课.XLSX", Data: book},
		Input{Name: "凭证.JPG", Data: jpegData.Bytes()},
		Input{Name: "照片.jpeg", Data: jpegData.Bytes()},
		Input{Name: "证明.PDF", Data: pdf},
	)
	got, attachments, err := ReadEntryBundle(data, true)
	if err != nil || !bytes.Equal(got, book) || len(attachments) != 4 ||
		!bytes.Equal(attachments["时间.PnG"], pngData.Bytes()) || !bytes.Equal(attachments["凭证.JPG"], jpegData.Bytes()) ||
		!bytes.Equal(attachments["照片.jpeg"], jpegData.Bytes()) || !bytes.Equal(attachments["证明.PDF"], pdf) {
		t.Fatalf("did not preserve workbook or exact basenames: %v, %v", err, attachments)
	}
	got, attachments, err = ReadEntryBundle(data, false)
	if err != nil || !bytes.Equal(got, book) || len(attachments) != 0 {
		t.Fatalf("roster-only bundle: %v, %v", err, attachments)
	}
}

func TestEntryBundleRejectsUnsafeMembers(t *testing.T) {
	book := Input{Name: "表.xlsx", Data: []byte("workbook")}
	proof := Input{Name: "A/凭证.PDF", Data: []byte("%PDF-1.4\n%%EOF")}
	for _, tc := range []struct {
		name    string
		members []Input
	}{
		{"missing workbook", []Input{proof}},
		{"empty workbook", []Input{{Name: book.Name}}},
		{"two workbooks", []Input{book, {Name: "表格/表2.XLSX", Data: book.Data}}},
		{"same basename", []Input{book, proof, {Name: "B/凭证.pdf", Data: proof.Data}}},
		{"empty attachment", []Input{book, {Name: proof.Name}}},
		{"directory named as workbook", []Input{book, {Name: "另一个.xlsx/"}}},
		{"implicit directory named as file", []Input{book, {Name: "凭证.pdf/附件.pdf", Data: proof.Data}}},
		{"parent path", []Input{book, {Name: "附件/../凭证.pdf", Data: proof.Data}}},
		{"absolute path", []Input{book, {Name: "/凭证.pdf", Data: proof.Data}}},
		{"windows path", []Input{book, {Name: `C:\凭证.pdf`, Data: proof.Data}}},
		{"invalid UTF-8", []Input{book, {Name: "\xff.pdf", Data: proof.Data}}},
		{"nested zip", []Input{book, {Name: "附件.zip", Data: packedInputs(t, proof)}}},
		{"disguised zip", []Input{book, {Name: "附件.png", Data: packedInputs(t, proof)}}},
		{"unknown hidden file", []Input{book, {Name: ".hidden", Data: proof.Data}}},
		{"unknown macOS file", []Input{book, {Name: "__MACOSX/其他.exe", Data: proof.Data}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := packedInputs(t, tc.members...)
			if _, _, err := ReadEntryBundle(data, true); err == nil {
				t.Fatal("accepted invalid upload")
			}
		})
	}
}

func TestEntryBundleArchiveBoundaries(t *testing.T) {
	book := Input{Name: "表.xlsx", Data: []byte("workbook")}
	proof := Input{Name: "a.pdf", Data: []byte("%PDF-1.4\n%%EOF")}
	entries := []Input{book}
	for i := range EntryMaxAttachments {
		entries = append(entries, Input{Name: fmt.Sprintf("%d.pdf", i), Data: proof.Data})
	}
	if _, files, err := ReadEntryBundle(packedInputs(t, entries...), true); err != nil || len(files) != EntryMaxAttachments {
		t.Fatalf("rejected maximum attachment count: %v", err)
	}
	if _, _, err := ReadEntryBundle(packedInputs(t, append(entries, proof)...), false); err == nil {
		t.Fatal("roster-only upload bypassed attachment count limit")
	}

	// Mutate the central directory instead of inflating oversized test fixtures.
	for _, tc := range []struct {
		name     string
		members  []Input
		edit     func([]byte)
		tooLarge bool
	}{
		{"encrypted", []Input{book}, func(h []byte) { h[8] |= 1 }, false},
		{"directory flag on file", []Input{book, proof}, func(h []byte) { h[38] |= 0x10 }, false},
		{"directory with data", []Input{book, proof}, func(h []byte) { h[46+len(proof.Name)-1] = '/' }, false},
		{"damaged attachment", []Input{book, proof}, func(h []byte) { h[16] ^= 1 }, false},
		{"damaged metadata", []Input{book, {Name: ".DS_Store", Data: proof.Data}}, func(h []byte) { h[16] ^= 1 }, false},
		{"attachment size", []Input{book, proof}, func(h []byte) { binary.LittleEndian.PutUint32(h[24:], EntryMaxAttachmentBytes+1) }, true},
		{"workbook size", []Input{book}, func(h []byte) { binary.LittleEndian.PutUint32(h[24:], EntryMaxBytes+1) }, true},
		{"aggregate size", []Input{proof, book}, func(h []byte) { binary.LittleEndian.PutUint32(h[24:], EntryMaxBytes) }, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := packedInputs(t, tc.members...)
			tc.edit(data[bytes.LastIndex(data, []byte("PK\x01\x02")):])
			_, _, err := ReadEntryBundle(data, false)
			if err == nil || errors.Is(err, ErrEntrySize) != tc.tooLarge {
				t.Fatalf("unexpected bundle result: %v", err)
			}
		})
	}
}
