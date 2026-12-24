package batch

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Only a literal WPS local image ID and display mode can stand in for a value.
// Never interpret the cached formula result, even for cells with value metadata.
var dispImage = regexp.MustCompile(`^(?i:=?\s*(?:_xlfn\.)?DISPIMG)\s*\(\s*"(ID_[A-Za-z0-9_-]{1,128})"\s*,\s*[01]\s*\)$`)

var errCellPicture = errors.New("单元格图片引用无效或缺失，请重新插入本地图片")

type cellPictures struct {
	// Indexed by the one-based vm attribute minus one, not by worksheet order.
	excel    []*zip.File
	excelErr error
	wps      map[string]*zip.File
	wpsErr   error
}

func (pics *cellPictures) resolve(p *workbookParts, c xmlCell) (*zip.File, error) {
	if c.Formula != nil {
		m := dispImage.FindStringSubmatch(strings.TrimSpace(*c.Formula))
		if m == nil {
			return nil, nil // the normal worksheet formula ban still applies
		}
		if c.Meta != "" {
			return nil, errCellPicture
		}
		if pics.wps == nil && pics.wpsErr == nil {
			pics.wps, pics.wpsErr = wpsPictures(p)
		}
		if pics.wpsErr != nil {
			return nil, pics.wpsErr
		}
		image := pics.wps[m[1]]
		if image == nil {
			return nil, errCellPicture
		}
		return image, nil
	}
	if c.Meta == "" {
		return nil, nil
	}
	if pics.excel == nil && pics.excelErr == nil {
		pics.excel, pics.excelErr = excelPictures(p)
	}
	if pics.excelErr != nil {
		return nil, pics.excelErr
	}
	vm := pictureIndex(c.Meta)
	if vm < 1 || vm > len(pics.excel) {
		return nil, errCellPicture
	}
	return pics.excel[vm-1], nil
}

// encoding/xml otherwise overwrites earlier values when a record contains
// multiple image names, blips or rich-value bindings.
type pictureReference string

func (r *pictureReference) UnmarshalXMLAttr(a xml.Attr) error {
	if *r != "" || a.Value == "" {
		return errCellPicture
	}
	*r = pictureReference(a.Value)
	return nil
}

func wpsPictures(p *workbookParts) (map[string]*zip.File, error) {
	const source = "xl/cellimages.xml"
	images, err := p.partLinks(source, "image")
	if err != nil {
		return nil, err
	}
	byID := make(map[string]*zip.File)
	err = pictureTable(p.files[source], "cellImages", "cellImage", func(d *xml.Decoder, e xml.StartElement) error {
		var item struct {
			Name struct {
				ID pictureReference `xml:"name,attr"`
			} `xml:"pic>nvPicPr>cNvPr"`
			Blip struct {
				Embed pictureReference `xml:"embed,attr"`
				Link  string           `xml:"link,attr"`
			} `xml:"pic>blipFill>blip"`
		}
		if d.DecodeElement(&item, &e) != nil {
			return errXML
		}
		id, image := string(item.Name.ID), images[string(item.Blip.Embed)]
		if id == "" || byID[id] != nil || item.Blip.Link != "" || image == nil {
			return errCellPicture
		}
		byID[id] = image
		return nil
	})
	return byID, err
}

// Indices in the XML select existing records. Never size a table from count
// attributes or indices supplied by the file.
func pictureIndex(raw string) int {
	n, err := strconv.ParseUint(raw, 10, 31)
	if err != nil {
		return -1
	}
	return int(n)
}

// A value metadata block can contain several types of records. Only the
// one-based type number of XLRICHVALUE selects the corresponding futureMetadata
// table. Its bk/rvb entries in turn point into rvData (both zero-based).
func pictureMetadata(f *zip.File) ([]int, error) {
	var types, richType int
	var future, values []int
	err := pictureTable(f, "metadata", "", func(d *xml.Decoder, e xml.StartElement) error {
		switch e.Name.Local {
		case "metadataTypes":
			if types != 0 {
				return errCellPicture
			}
			return pictureChildren(d, "metadataType", func(d *xml.Decoder, e xml.StartElement) error {
				types++
				if attr(e, "name") == "XLRICHVALUE" {
					if richType != 0 {
						return errCellPicture
					}
					richType = types
				}
				return d.Skip()
			})
		case "futureMetadata":
			if attr(e, "name") != "XLRICHVALUE" {
				return d.Skip()
			}
			if future != nil {
				return errCellPicture
			}
			return pictureChildren(d, "bk", func(d *xml.Decoder, e xml.StartElement) error {
				var block struct {
					Rich struct {
						Index pictureReference `xml:"i,attr"`
					} `xml:"extLst>ext>rvb"`
				}
				if d.DecodeElement(&block, &e) != nil {
					return errXML
				}
				index := pictureIndex(string(block.Rich.Index))
				if index < 0 {
					return errCellPicture
				}
				future = append(future, index)
				return nil
			})
		case "valueMetadata":
			if values != nil {
				return errCellPicture
			}
			return pictureChildren(d, "bk", func(d *xml.Decoder, _ xml.StartElement) error {
				index, err := richValueIndex(d, types, richType, future)
				values = append(values, index)
				return err
			})
		default:
			return d.Skip() // in particular, cellMetadata is addressed by cm, not vm
		}
	})
	return values, err
}

func richValueIndex(d *xml.Decoder, types, richType int, future []int) (int, error) {
	index := -1 // a block without any rich value
	seen := false
	err := pictureChildren(d, "rc", func(d *xml.Decoder, e xml.StartElement) error {
		seen = true
		t := pictureIndex(attr(e, "t"))
		if t < 1 || t > types {
			return errCellPicture
		}
		if t == richType {
			v := pictureIndex(attr(e, "v"))
			if index >= 0 || v < 0 || v >= len(future) {
				return errCellPicture
			}
			index = future[v]
		}
		return d.Skip()
	})
	if !seen {
		return -1, errCellPicture
	}
	return index, err
}

func excelPictures(p *workbookParts) ([]*zip.File, error) {
	values, err := pictureMetadata(p.files["xl/metadata.xml"])
	if err != nil {
		return nil, err
	}
	byVM := make([]*zip.File, len(values))
	var rich []*zip.File
	for i, index := range values {
		if index < 0 {
			continue
		}
		if rich == nil {
			rich, err = richPictures(p)
			if err != nil {
				return nil, err
			}
		}
		if index >= len(rich) {
			return nil, errCellPicture
		}
		byVM[i] = rich[index]
	}
	return byVM, nil
}

// The location of LocalImageIdentifier among the v fields is defined
// separately by each structure. Other rich types are not image references.
func pictureColumns(f *zip.File) ([]int, error) {
	var columns []int
	err := pictureTable(f, "rvStructures", "s", func(d *xml.Decoder, e xml.StartElement) error {
		if attr(e, "t") != "_localImage" {
			columns = append(columns, -1)
			return d.Skip()
		}
		key, column := 0, -1
		err := pictureChildren(d, "k", func(d *xml.Decoder, e xml.StartElement) error {
			if attr(e, "n") == "_rvRel:LocalImageIdentifier" {
				if column >= 0 || attr(e, "t") != "i" {
					return errCellPicture
				}
				column = key
			}
			key++
			return d.Skip()
		})
		if column < 0 {
			return errCellPicture
		}
		columns = append(columns, column)
		return err
	})
	return columns, err
}

func pictureRelations(p *workbookParts) ([]*zip.File, error) {
	const source = "xl/richData/richValueRel.xml"
	images, err := p.partLinks(source, "image")
	if err != nil {
		return nil, err
	}
	var rels []*zip.File
	err = pictureTable(p.files[source], "richValueRels", "rel", func(d *xml.Decoder, e xml.StartElement) error {
		rels = append(rels, images[attr(e, "id")])
		return d.Skip()
	})
	return rels, err
}

func richPictures(p *workbookParts) ([]*zip.File, error) {
	const dir = "xl/richData/"
	columns, err := pictureColumns(p.files[dir+"rdrichvaluestructure.xml"])
	if err != nil {
		return nil, err
	}
	var rich, rels []*zip.File
	err = pictureTable(p.files[dir+"rdrichvalue.xml"], "rvData", "rv", func(d *xml.Decoder, e xml.StartElement) error {
		s := pictureIndex(attr(e, "s"))
		if s < 0 || s >= len(columns) {
			return errCellPicture
		}
		if columns[s] < 0 {
			rich = append(rich, nil)
			return d.Skip()
		}
		if rels == nil {
			rels, err = pictureRelations(p)
			if err != nil {
				return err
			}
		}
		field, rel := -1, -1
		err := pictureChildren(d, "v", func(d *xml.Decoder, e xml.StartElement) error {
			field++
			if field != columns[s] {
				return d.Skip()
			}
			var value string
			if d.DecodeElement(&value, &e) != nil {
				return errXML
			}
			rel = pictureIndex(value)
			return nil
		})
		if rel < 0 || rel >= len(rels) || rels[rel] == nil {
			return errCellPicture
		}
		rich = append(rich, rels[rel])
		return err
	})
	return rich, err
}

// Read tables one record at a time, including nested lists of fields. A row
// handler consumes its element. Only direct children can contribute to indices.
func pictureTable(f *zip.File, root, row string, visit func(*xml.Decoder, xml.StartElement) error) error {
	seen := false
	err := readPart(f, root, func(d *xml.Decoder, e xml.StartElement) error {
		if seen || e.Name.Local != root {
			return errXML
		}
		seen = true
		return pictureChildren(d, row, visit)
	})
	if err != nil {
		return err
	}
	if !seen {
		return errXML
	}
	return nil
}

func pictureChildren(d *xml.Decoder, name string, visit func(*xml.Decoder, xml.StartElement) error) error {
	for n := 0; ; {
		token, err := d.Token()
		if err != nil {
			return errXML
		}
		switch e := token.(type) {
		case xml.Directive:
			return errXML
		case xml.EndElement:
			return nil
		case xml.StartElement:
			if name != "" && e.Name.Local != name {
				if d.Skip() != nil {
					return errXML
				}
				continue
			}
			n++
			if n > 100000 {
				return errors.New("单元格图片元数据过多，请分批提交")
			}
			if err := visit(d, e); err != nil {
				if _, ok := err.(*xml.SyntaxError); ok {
					return errXML
				}
				return err
			}
		}
	}
}
