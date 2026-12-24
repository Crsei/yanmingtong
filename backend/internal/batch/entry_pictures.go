package batch

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
)

// Relationship IDs are local to their source part, not global indices into
// xl/media. Resolve paths inside this workbook only; never follow a URL.
func (p *workbookParts) partLinks(source, kind string) (map[string]*zip.File, error) {
	dir := path.Dir(source)
	rels := p.files[path.Join(dir, "_rels", path.Base(source)+".rels")]
	if rels == nil {
		return nil, nil
	}
	links := make(map[string]*zip.File)
	invalid := errors.New("图片引用无效、重复或指向工作簿外部，请重新插入本地图片")
	err := readPart(rels, "", func(_ *xml.Decoder, e xml.StartElement) error {
		if e.Name.Local != "Relationship" || !strings.EqualFold(path.Base(attr(e, "Type")), kind) {
			return nil
		}
		id, mode := attr(e, "Id"), attr(e, "TargetMode")
		u, err := url.Parse(attr(e, "Target"))
		if err != nil || u.Scheme != "" || u.Host != "" || u.Path == "" || u.Fragment != "" || u.RawQuery != "" ||
			id == "" || links[id] != nil || mode != "" && !strings.EqualFold(mode, "Internal") {
			return invalid
		}
		target, absolute := strings.CutPrefix(u.Path, "/")
		if !absolute {
			target = path.Join(dir, target)
		}
		if !safeMember(target) || !strings.HasPrefix(target, "xl/") || p.files[target] == nil {
			return invalid
		}
		links[id] = p.files[target]
		return nil
	})
	return links, err
}

type entryPicture struct {
	line, col int
	file      *zip.File
}

func (p *workbookParts) addPicture(line, col int, file *zip.File) error {
	if len(p.pictures) >= EntryMaxAttachments {
		return errors.New("工作簿内图片超过 200 张，请分批提交")
	}
	p.pictures = append(p.pictures, entryPicture{line, col, file})
	return nil
}

// Both oneCellAnchor and twoCellAnchor use a zero-based top-left marker.
// The bottom-right corner depends on the rendered size, not the lesson.
func (p *workbookParts) readDrawing(sheet, id string) error {
	drawings, err := p.partLinks(sheet, "drawing")
	if err != nil {
		return err
	}
	drawing := drawings[id]
	if drawing == nil || !strings.HasPrefix(drawing.Name, "xl/drawings/") {
		return errors.New("「授课」表图片图层缺失，请重新粘贴图片")
	}
	images, err := p.partLinks(drawing.Name, "image")
	if err != nil {
		return err
	}
	var marker struct {
		Col *int `xml:"col"`
		Row *int `xml:"row"`
	}
	var anchored, picture, linked bool
	invalid := errors.New("「授课」表图片无法定位。请取消组合，将每张图片左上角放在对应行的 P 或 Q 列内。")
	err = readPart(drawing, "from", func(d *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "oneCellAnchor", "twoCellAnchor":
			if picture && !linked {
				return invalid
			}
			anchored, picture, linked = true, false, false
			marker.Row, marker.Col = nil, nil
		case "absoluteAnchor", "grpSp":
			return invalid
		case "from":
			if !anchored || marker.Row != nil || d.DecodeElement(&marker, &e) != nil || marker.Row == nil || marker.Col == nil ||
				*marker.Row < 0 || *marker.Row >= 1048576 || *marker.Col < 0 || *marker.Col >= 16384 {
				return invalid
			}
		case "pic":
			if picture || marker.Row == nil {
				return invalid
			}
			picture = true
		case "blip":
			if !picture || linked || attr(e, "link") != "" {
				return invalid
			}
			linked = true
			return p.addPicture(*marker.Row+1, *marker.Col+1, images[attr(e, "embed")])
		}
		return nil
	})
	if err == nil && picture && !linked {
		return invalid
	}
	return err
}

func (w *workbookReader) bindPictures(pictures []entryPicture) {
	lessons := make(map[int]*row)
	for _, x := range w.Rows {
		if x.Sheet == "授课" {
			lessons[x.Line] = x
		}
	}
	media := make(map[*zip.File][]byte)
	remaining := EntryMaxBytes
	for _, pic := range pictures {
		line, f := pic.line, pic.file
		field := "授课凭证文件名"
		switch pic.col {
		case 16:
		case 17:
			field = "参会时间截图文件名"
		default:
			w.issue("授课", line, "图片位置", fmt.Sprintf("图片左上角在第 %d 列，请移到 P（授课凭证）或 Q（参会时间截图）列。", pic.col))
			continue
		}
		x := lessons[line]
		if x == nil {
			w.issue("授课", line, field, "图片所在行没有授课记录，请移到第 5 行起对应的课次。")
			continue
		}
		if x.Files[field] != nil {
			w.issue("授课", line, field, "同一格只能放一张图片，请移除重复图片。")
			continue
		}
		if f == nil || !strings.HasPrefix(f.Name, "xl/media/") || f.UncompressedSize64 == 0 || f.UncompressedSize64 > EntryMaxAttachmentBytes {
			w.issue("授课", line, field, "内嵌图片缺失、为空或超过 10 MiB，请重新插入。")
			continue
		}
		ext := strings.ToLower(path.Ext(f.Name))
		if ext == ".jpeg" {
			ext = ".jpg"
		}
		if ext != ".png" && ext != ".jpg" {
			w.issue("授课", line, field, "内嵌图片只接受 PNG 或 JPEG。")
			continue
		}
		name := x.V[field]
		if name == "" {
			// Row numbers and OOXML part names can change on sorting or re-saving.
			key := sha256.Sum256([]byte(x.V["部门编码"] + "\x00" + strings.ToLower(x.Key)))
			name = fmt.Sprintf("%s-%x%s", strings.TrimSuffix(field, "文件名"), key[:8], ext)
		} else if suffix := strings.ToLower(path.Ext(name)); !safeMember(name) || name != path.Base(name) || len(name) > 255 || (suffix != ext && !(ext == ".jpg" && suffix == ".jpeg")) {
			w.issue("授课", line, field, "图片与格内文件名不符。直接粘贴时请清空该格文字。")
			continue
		}
		remaining -= int(f.UncompressedSize64)
		if remaining < 0 {
			w.issue("授课", line, field, "内嵌图片合计超过 64 MiB，请分批导入。")
			return
		}
		data := media[f]
		if data == nil {
			var err error
			data, err = memberBytes(f)
			if err != nil {
				w.issue("授课", line, field, err.Error())
				continue
			}
			media[f] = data
		}
		if x.Files == nil {
			x.Files = make(map[string][]byte, 2)
		}
		x.V[field], x.Files[field] = name, data
	}
}
