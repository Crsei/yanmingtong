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
	"slices"
	"strings"

	"golang.org/x/image/draw"
	"yanmingtong/backend/internal/batch"
	"yanmingtong/backend/internal/files"
)

type importPreview struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Embedded  bool   `json:"embedded"`
	Thumbnail []byte `json:"thumbnail,omitempty"`
}

// Use one set of attachment checks, digests and private uploads for all three
// sources. Do not mutate the caller's files when the same input is replayed.
func (r *importRun) includePictures(rows []batch.EntryRow) []batch.Issue {
	remaining := batch.EntryMaxBytes
	var names map[string]bool
	var issues []batch.Issue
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
				issues = append(issues, batch.Issue{Sheet: row.Sheet, Row: row.Line, Field: field, Message: "表内图片与其他附件重名，已忽略该项。"})
				delete(row.Fields, field)
				continue
			}
			remaining -= len(data)
			if len(r.input.Attachments) >= batch.EntryMaxAttachments || remaining < 0 {
				return []batch.Issue{{Sheet: "授课", Field: field, Message: "表内图片和其他附件合计最多 200 份、64 MiB，请分批导入。"}}
			}
			names[key] = true
			r.input.Attachments[name] = data
		}
	}
	return issues
}

// Resolve optional evidence before applying any row. The preview and commit
// must omit exactly the same files, including corrupt images and name clashes.
func (r *importRun) prepareAttachments(ctx context.Context, rows []batch.EntryRow) (map[int][]importPreview, []batch.Issue, error) {
	remaining := 512 << 20
	used := make(map[string]int)
	previews := make(map[int][]importPreview)
	var issues []batch.Issue
	for _, row := range rows {
		if row.Sheet != "授课" {
			continue
		}
		for _, field := range []string{proofName, attendanceName} {
			name := row.Fields[field]
			if name == "" {
				continue
			}
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			data := r.input.Attachments[name]
			ext := strings.ToLower(path.Ext(name))
			item := importPreview{Kind: "proof", Name: name, Embedded: row.Pictures[field] != nil}
			if field == attendanceName {
				item.Kind = "attendance"
			}
			message := ""
			switch {
			case used[name] != 0:
				message = "同一附件不能重复关联。"
			case strings.ContainsAny(name, `/\\:`):
				message = "请只填文件名，不填路径。"
			case field == attendanceName && ext != ".png" && ext != ".jpeg" && ext != ".jpg":
				message = "参会截图仅接受 PNG 或 JPEG。"
			case data == nil && field == attendanceName && !row.NonHourly():
				// A later pass may supply the named attendance screenshot.
				used[name] = row.Line
				continue
			case data == nil:
				message = "未选择同名附件。"
			case files.ValidateImport(name, data) != nil:
				message = "附件损坏或与扩展名不符。"
			case field == attendanceName && row.Fields[proofName] != "" && r.checksums[name] == r.checksums[row.Fields[proofName]]:
				message = "与授课凭证为同一文件。"
			case ext != ".pdf":
				var err error
				item.Thumbnail, err = lessonThumbnail(data, &remaining)
				if err != nil {
					message = err.Error()
				}
			}
			used[name] = row.Line
			if message != "" {
				issues = append(issues, batch.Issue{Sheet: row.Sheet, Row: row.Line, Field: field, Message: "已忽略该项：" + message})
				delete(row.Fields, field)
			} else if r.input.Digest == "" {
				previews[row.Line] = append(previews[row.Line], item)
			}
		}
	}
	var unused []string
	for name := range r.input.Attachments {
		if used[name] == 0 {
			unused = append(unused, name)
		}
	}
	slices.Sort(unused)
	for _, name := range unused {
		issues = append(issues, batch.Issue{Sheet: "授课", Field: "授课附件", Message: "已忽略表中未引用的附件「" + name + "」。"})
	}
	return previews, issues, nil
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
