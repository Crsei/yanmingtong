package files

import "encoding/binary"

// Inspect ISO BMFF containers, not just the shared MP4 audio/video signature.
// Skip media payloads without decoding frames. The nesting depth is fixed by
// the lookups below, never by the input, and box sizes cannot escape a parent.
func validRecording(data []byte) bool {
	if len(data) < 8 || string(data[4:8]) != "ftyp" {
		return false
	}
	var brand, video, media bool
	ok := eachBox(data, func(tag, payload []byte) {
		switch string(tag) {
		case "ftyp":
			if len(payload) < 8 || len(payload)%4 != 0 {
				return
			}
			for offset := 0; offset < len(payload); offset += 4 {
				if offset == 4 { // minor version, not a compatible brand
					continue
				}
				switch string(payload[offset : offset+4]) {
				case "mp41", "mp42", "isom", "iso2", "iso3", "iso4", "iso5", "iso6", "iso7", "iso8", "iso9", "avc1":
					brand = true
					return
				}
			}
		case "moov":
			video = hasVideoTrack(payload)
		case "mdat":
			media = media || len(payload) != 0
		}
	})
	return ok && brand && video && media
}

func hasVideoTrack(movie []byte) bool {
	var video bool
	ok := eachBox(movie, func(tag, track []byte) {
		if video || string(tag) != "trak" {
			return
		}
		media := childBox(track, "mdia")
		handler := childBox(media, "hdlr")
		if len(handler) < 24 || string(handler[8:12]) != "vide" {
			return
		}
		table := childBox(childBox(media, "minf"), "stbl")
		descriptions := childBox(table, "stsd")
		if len(descriptions) < 8 {
			return
		}
		var count uint32
		var visual bool
		valid := eachBox(descriptions[8:], func(_, sample []byte) {
			count++
			// A VisualSampleEntry includes non-zero width and height.
			if len(sample) >= 78 && binary.BigEndian.Uint16(sample[24:]) > 0 && binary.BigEndian.Uint16(sample[26:]) > 0 {
				visual = true
			}
		})
		video = valid && visual && count == binary.BigEndian.Uint32(descriptions[4:])
	})
	return ok && video
}

func childBox(data []byte, name string) []byte {
	var found []byte
	if !eachBox(data, func(tag, payload []byte) {
		if string(tag) == name {
			found = payload
		}
	}) {
		return nil
	}
	return found
}

func eachBox(data []byte, visit func(tag, payload []byte)) bool {
	for len(data) > 0 {
		if len(data) < 8 {
			return false
		}
		header := uint64(8)
		size := uint64(binary.BigEndian.Uint32(data))
		switch size {
		case 0:
			size = uint64(len(data))
		case 1:
			if len(data) < 16 {
				return false
			}
			size = binary.BigEndian.Uint64(data[8:])
			header = 16
		}
		if size < header || size > uint64(len(data)) {
			return false
		}
		visit(data[4:8], data[header:size])
		data = data[size:]
	}
	return true
}
