package administration

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"strings"
	"testing"
)

func TestLessonThumbnailLimits(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewGray(image.Rect(0, 0, 16, 10))); err != nil {
		t.Fatal(err)
	}
	left := 159
	if b, err := lessonThumbnail(data.Bytes(), &left); err == nil || b != nil || !strings.Contains(err.Error(), "总像素") {
		t.Fatal("did not enforce the aggregate pixel limit")
	}
	// Keep a valid IHDR and IEND, but omit the image stream.
	incomplete := append(bytes.Clone(data.Bytes()[:33]), data.Bytes()[data.Len()-12:]...)
	left = 512 << 20
	if b, err := lessonThumbnail(incomplete, &left); err == nil || b != nil {
		t.Fatal("invalid image previewed")
	}
	binary.BigEndian.PutUint32(incomplete[16:], 10000)
	binary.BigEndian.PutUint32(incomplete[20:], 10000)
	binary.BigEndian.PutUint32(incomplete[29:], crc32.ChecksumIEEE(incomplete[12:29]))
	if b, err := lessonThumbnail(incomplete, &left); err == nil || b != nil || !strings.Contains(err.Error(), "分辨率") {
		t.Fatal("oversized image not rejected before rendering")
	}
}
