package batch

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	"yanmingtong/backend/internal/files"
)

const (
	EntryMaxBytes           = 64 << 20
	EntryMaxAttachmentBytes = 10 << 20
	EntryMaxAttachments     = 200
)

var ErrEntrySize = errors.New("上传文件合计和 ZIP 解压后文件合计均不能超过 64 MiB，单件附件不能超过 10 MiB。")

func entryMetadata(name, base string) bool {
	return base == ".DS_Store" || strings.EqualFold(base, "Thumbs.db") ||
		(strings.HasPrefix(name, "__MACOSX/") && strings.HasPrefix(base, "._") && len(base) > 2)
}

// ReadEntryBundle extracts one web import, not an offline multi-workbook handoff.
// Roster-only imports still check the entire archive but retain no evidence.
func ReadEntryBundle(data []byte, keepAttachments bool) ([]byte, map[string][]byte, error) {
	if len(data) > EntryMaxBytes {
		return nil, nil, ErrEntrySize
	}
	var r batchReader
	members, err := r.archive(data, EntryMaxBytes)
	if errors.Is(err, errArchiveSize) || r.expanded > EntryMaxBytes {
		return nil, nil, ErrEntrySize
	}
	if err != nil {
		return nil, nil, fmt.Errorf("无法读取 ZIP：%w。", err)
	}

	var workbook []byte
	attachments := make(map[string][]byte)
	for _, f := range members {
		// ZIPs need not include explicit directory entries. Check the implicit
		// ones too, so a workbook or proof cannot masquerade as a directory.
		for rest := f.Name; ; {
			dir, next, found := strings.Cut(rest, "/")
			if !found {
				break
			}
			switch strings.ToLower(path.Ext(dir)) {
			case ".xlsx", ".zip", ".png", ".jpg", ".jpeg", ".pdf":
				return nil, nil, fmt.Errorf("ZIP 内的「%s」是目录，请放入实际文件。", dir)
			}
			rest = next
		}
		if f.Mode().IsDir() {
			if f.Mode().Type() != fs.ModeDir || !strings.HasSuffix(f.Name, "/") || f.UncompressedSize64 != 0 || f.CompressedSize64 != 0 || f.CRC32 != 0 {
				return nil, nil, errors.New("ZIP 内含无效目录或伪装成目录的文件。")
			}
			continue
		}
		name := path.Base(f.Name)
		if len(name) > 255 {
			return nil, nil, errors.New("ZIP 内的文件名不能超过 255 字节。")
		}
		metadata := entryMetadata(f.Name, name)
		ext := strings.ToLower(path.Ext(name))
		switch {
		case metadata:
			// Ignore only known OS metadata, and verify its checksum below.
		case f.UncompressedSize64 == 0:
			return nil, nil, fmt.Errorf("ZIP 内的「%s」不能为空。", name)
		case ext == ".xlsx":
			if workbook != nil {
				return nil, nil, errors.New("ZIP 内只能放一个 XLSX 工作簿。")
			}
		case ext == ".png" || ext == ".jpg" || ext == ".jpeg" || ext == ".pdf":
			if f.UncompressedSize64 > EntryMaxAttachmentBytes {
				return nil, nil, ErrEntrySize
			}
			if len(attachments) >= EntryMaxAttachments {
				return nil, nil, errors.New("ZIP 内的授课附件不能超过 200 个。")
			}
			for other := range attachments {
				if strings.EqualFold(other, name) {
					return nil, nil, fmt.Errorf("ZIP 内的附件「%s」重名，即使目录或大小写不同也请使用不同文件名。", name)
				}
			}
		default:
			return nil, nil, fmt.Errorf("ZIP 内不支持「%s」，只允许一个 XLSX 工作簿及 PNG、JPEG、PDF 附件，不能嵌套压缩包。", name)
		}
		b, err := memberBytes(f)
		if err != nil {
			return nil, nil, fmt.Errorf("ZIP 内的「%s」损坏：%w。", name, err)
		}
		if metadata {
			continue
		}
		if ext == ".xlsx" {
			workbook = b
			continue
		}
		if files.ValidateImport(name, b) != nil {
			return nil, nil, fmt.Errorf("ZIP 内的附件「%s」已损坏或内容与扩展名不符，请使用有效的 PNG、JPEG 或 PDF 文件。", name)
		}
		if !keepAttachments {
			b = nil
		}
		attachments[name] = b
	}
	if workbook == nil {
		return nil, nil, errors.New("ZIP 内缺少 XLSX 工作簿。")
	}
	if !keepAttachments {
		attachments = nil
	}
	return workbook, attachments, nil
}
