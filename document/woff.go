package document

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"slices"
)

const maxUnpackedFontBytes = 8 << 20

// unpackFontData returns raw SFNT (TrueType/OpenType) bytes, decompressing
// WOFF 1.0 containers when present while enforcing size and table bounds.
func unpackFontData(data []byte) ([]byte, error) {
	if len(data) < 4 || string(data[:4]) != "wOFF" {
		return data, nil
	}
	if len(data) < 44 {
		return nil, fmt.Errorf("woff: truncated header")
	}
	flavor := data[4:8]
	totalLength := uint64(binary.BigEndian.Uint32(data[8:12]))
	if totalLength > uint64(len(data)) {
		return nil, fmt.Errorf("woff: length exceeds input")
	}
	numTables := int(binary.BigEndian.Uint16(data[12:14]))
	totalSfntSize := uint64(binary.BigEndian.Uint32(data[16:20]))
	if numTables <= 0 || numTables > 128 {
		return nil, fmt.Errorf("woff: invalid table count %d", numTables)
	}
	if totalSfntSize == 0 || totalSfntSize > maxUnpackedFontBytes {
		return nil, fmt.Errorf("woff: unpacked size %d outside bounds", totalSfntSize)
	}
	if 44+numTables*20 > len(data) {
		return nil, fmt.Errorf("woff: truncated table directory")
	}

	type woffTable struct {
		tag      [4]byte
		checksum uint32
		raw      []byte
	}
	tables := make([]woffTable, numTables)
	sumBytes := uint64(12 + numTables*16)
	for i := range numTables {
		off := 44 + i*20
		var t woffTable
		copy(t.tag[:], data[off:off+4])
		tOff := uint64(binary.BigEndian.Uint32(data[off+4 : off+8]))
		compLen := uint64(binary.BigEndian.Uint32(data[off+8 : off+12]))
		origLen := uint64(binary.BigEndian.Uint32(data[off+12 : off+16]))
		t.checksum = binary.BigEndian.Uint32(data[off+16 : off+20])
		if tOff < 44 || compLen > origLen || origLen > maxUnpackedFontBytes || tOff+compLen > uint64(len(data)) {
			return nil, fmt.Errorf("woff: invalid table %q bounds", string(t.tag[:]))
		}
		padded := (origLen + 3) &^ 3
		if sumBytes+padded > maxUnpackedFontBytes {
			return nil, fmt.Errorf("woff: unpacked tables exceed limit")
		}
		sumBytes += padded
		chunk := data[int(tOff):int(tOff+compLen)]
		if compLen == origLen {
			t.raw = chunk
		} else {
			zr, err := zlib.NewReader(bytes.NewReader(chunk))
			if err != nil {
				return nil, fmt.Errorf("woff: zlib %q: %w", string(t.tag[:]), err)
			}
			decoded, err := io.ReadAll(io.LimitReader(zr, int64(origLen)+1))
			_ = zr.Close()
			if err != nil {
				return nil, fmt.Errorf("woff: decompress %q: %w", string(t.tag[:]), err)
			}
			if uint64(len(decoded)) != origLen {
				return nil, fmt.Errorf("woff: %q decompressed %d bytes, want %d", string(t.tag[:]), len(decoded), origLen)
			}
			t.raw = decoded
		}
		tables[i] = t
	}
	slices.SortFunc(tables, func(a, b woffTable) int {
		return bytes.Compare(a.tag[:], b.tag[:])
	})

	entrySelector := 0
	searchRange := 16
	for searchRange*2 <= numTables*16 {
		searchRange *= 2
		entrySelector++
	}
	rangeShift := numTables*16 - searchRange

	out := make([]byte, 0, int(sumBytes))
	out = append(out, flavor...)
	out = binary.BigEndian.AppendUint16(out, uint16(numTables))
	out = binary.BigEndian.AppendUint16(out, uint16(searchRange))
	out = binary.BigEndian.AppendUint16(out, uint16(entrySelector))
	out = binary.BigEndian.AppendUint16(out, uint16(rangeShift))

	dataOffset := uint32(12 + numTables*16)
	for _, t := range tables {
		out = append(out, t.tag[:]...)
		out = binary.BigEndian.AppendUint32(out, t.checksum)
		out = binary.BigEndian.AppendUint32(out, dataOffset)
		out = binary.BigEndian.AppendUint32(out, uint32(len(t.raw)))
		dataOffset += uint32((len(t.raw) + 3) &^ 3)
	}
	var pad [4]byte
	for _, t := range tables {
		out = append(out, t.raw...)
		if rem := (4 - len(t.raw)%4) % 4; rem > 0 {
			out = append(out, pad[:rem]...)
		}
	}
	return out, nil
}

// sfntTable locates a 4-byte OpenType table tag in raw SFNT bytes.
func sfntTable(sfntData []byte, tag string) ([]byte, bool) {
	if len(tag) != 4 || len(sfntData) < 12 {
		return nil, false
	}
	sig := string(sfntData[:4])
	if sig != "\x00\x01\x00\x00" && sig != "OTTO" && sig != "true" {
		return nil, false
	}
	numTables := int(binary.BigEndian.Uint16(sfntData[4:6]))
	if numTables <= 0 || numTables > 256 || 12+numTables*16 > len(sfntData) {
		return nil, false
	}
	for i := range numTables {
		rec := 12 + i*16
		if string(sfntData[rec:rec+4]) == tag {
			off := uint64(binary.BigEndian.Uint32(sfntData[rec+8 : rec+12]))
			length := uint64(binary.BigEndian.Uint32(sfntData[rec+12 : rec+16]))
			if off < 12 || off+length > uint64(len(sfntData)) {
				return nil, false
			}
			return sfntData[int(off):int(off+length)], true
		}
	}
	return nil, false
}
