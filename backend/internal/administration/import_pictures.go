package administration

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	_ "image/png"
	"maps"
	"path"
	"strings"

	"golang.org/x/image/draw"
	"yanmingtong/backend/internal/batch"
)

type importPreview struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Embedded  bool   `json:"embedded"`
	Thumbnail []byte `json:"thumbnail,omitempty"`
}

func pictureIssue(row batch.EntryRow, field, message string) []batch.Issue {
	return []batch.Issue{{Sheet: row.Sheet, Row: row.Line, Field: field, Message: message}}
}

// Use one set of attachment checks, digests and private uploads for all three
// sources. Do not mutate the caller's files when the same input is replayed.
func (r *importRun) includePictures(rows []batch.EntryRow) []batch.Issue {
	remaining := batch.EntryMaxBytes
	var names map[string]bool
	for _, row := range rows {
		if len(row.Pictures) == 0 {
			continue
		}
		if names == nil {
			names = make(map[string]bool)
			files := make(map[string][]byte, len(r.input.Attachments))
			maps.Copy(files, r.input.Attachments)
			r.input.Attachments = files
			for name, data := range files {
				remaining -= len(data)
				names[strings.ToLower(name)] = true
			}
		}
		for _, field := range []string{proofName, attendanceName} {
			data := row.Pictures[field]
			if data == nil {
				continue
			}
			name := row.Fields[field]
			key := strings.ToLower(name)
			if names[key] {
				return pictureIssue(row, field, "表内图片与其他附件重名，请移除重复的附件或清空图片所在格的文字。")
			}
			remaining -= len(data)
			if len(r.input.Attachments) >= batch.EntryMaxAttachments || remaining < 0 {
				return pictureIssue(row, field, "表内图片和其他附件合计最多 200 份、64 MiB，请分批导入。")
			}
			names[key] = true
			r.input.Attachments[name] = data
		}
	}
	return nil
}

func (r *importRun) previewAttachments(ctx context.Context, rows []batch.EntryRow, changes []importChange) ([]batch.Issue, error) {
	remaining := 512 << 20 // cumulative decoded pixels; large uniform images can compress to a few KiB
	for i, row := range rows {
		if row.Sheet != "授课" {
			continue
		}
		for _, field := range []string{proofName, attendanceName} {
			name := row.Fields[field]
			data := r.input.Attachments[name]
			if data == nil {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			item := importPreview{Kind: "proof", Name: name, Embedded: row.Pictures[field] != nil}
			if field == attendanceName {
				item.Kind = "attendance"
			}
			if !strings.EqualFold(path.Ext(name), ".pdf") {
				var err error
				item.Thumbnail, err = lessonThumbnail(data, &remaining)
				if err != nil {
					return pictureIssue(row, field, err.Error()), nil
				}
			}
			changes[i].Attachments = append(changes[i].Attachments, item)
		}
	}
	return nil, nil
}

// Decode one bounded image at a time and return only a re-encoded preview;
// neither original metadata nor an original-file access URL goes to the client.
func lessonThumbnail(data []byte, remaining *int) ([]byte, error) {
	invalid := errors.New("图片损坏或无法读取，请重新插入 PNG 或 JPEG 原件。")
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, invalid
	}
	if cfg.Width > (16<<20)/cfg.Height {
		return nil, errors.New("图片分辨率过高，请压缩到 1677 万像素以内。")
	}
	*remaining -= cfg.Width * cfg.Height
	if *remaining < 0 {
		return nil, errors.New("本批图片总像素过多，请降低分辨率或分批导入。")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, invalid
	}
	const side = 480
	largest := max(side, cfg.Width, cfg.Height)
	bounds := image.Rect(0, 0, max(1, cfg.Width*side/largest), max(1, cfg.Height*side/largest))
	dst := image.NewRGBA(bounds)
	draw.Draw(dst, bounds, image.White, image.Point{}, draw.Src)
	draw.ApproxBiLinear.Scale(dst, bounds, src, src.Bounds(), draw.Over, nil)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: 82}); err != nil {
		return nil, invalid
	}
	return out.Bytes(), nil
}
