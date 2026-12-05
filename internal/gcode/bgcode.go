package gcode

import (
	"bytes"
	"compress/flate"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// A .bgcode file, as libbgcode writes it: a header, then blocks. Each block
// has a header (type, compression, sizes), parameters, its data and maybe a
// CRC32. The metadata blocks hold key=value lines, plain or deflated; the
// G-code blocks are packed with heatshrink and are skipped, since every value
// this package reads, the object names included, is in the metadata.

var bgcodeMagic = []byte("GCDE")

const (
	blockFileMetadata    = 0
	blockGcode           = 1
	blockSlicerMetadata  = 2
	blockPrinterMetadata = 3
	blockPrintMetadata   = 4
	blockThumbnail       = 5

	compressNone    = 0
	compressDeflate = 1

	checksumCRC32 = 1

	maxMetadataBlock = 16 << 20 // a metadata block larger than this is skipped
)

var errNotBgcode = errors.New("gcode: not a binary G-code file")

// readBgcode answers the text of every metadata block of a .bgcode file, one
// key=value a line. It reads only the metadata, however large the file.
func readBgcode(file *os.File) (string, error) {
	var header [10]byte
	if _, err := io.ReadFull(file, header[:]); err != nil || !bytes.Equal(header[:4], bgcodeMagic) {
		return "", errNotBgcode
	}

	checksum := binary.LittleEndian.Uint16(header[8:10])

	var out bytes.Buffer

	for {
		var head [8]byte
		if _, err := io.ReadFull(file, head[:]); err != nil {
			break // the end, or a cut file: keep what was read
		}

		kind := binary.LittleEndian.Uint16(head[0:2])
		compression := binary.LittleEndian.Uint16(head[2:4])
		size := int64(binary.LittleEndian.Uint32(head[4:8]))
		stored := size

		if compression != compressNone {
			var compressed [4]byte
			if _, err := io.ReadFull(file, compressed[:]); err != nil {
				break
			}

			stored = int64(binary.LittleEndian.Uint32(compressed[:]))
		}

		params := int64(2)
		if kind == blockThumbnail {
			params = 6
		}

		if _, err := file.Seek(params, io.SeekCurrent); err != nil {
			break
		}

		metadata := kind == blockFileMetadata || kind == blockSlicerMetadata ||
			kind == blockPrinterMetadata || kind == blockPrintMetadata

		if metadata && stored <= maxMetadataBlock && size <= maxMetadataBlock &&
			(compression == compressNone || compression == compressDeflate) {
			data := make([]byte, stored)
			if _, err := io.ReadFull(file, data); err != nil {
				break
			}

			if compression == compressDeflate {
				data = inflate(data, size)
			}

			out.Write(data)
			out.WriteByte('\n')
		} else if _, err := file.Seek(stored, io.SeekCurrent); err != nil {
			break
		}

		if checksum == checksumCRC32 {
			if _, err := file.Seek(4, io.SeekCurrent); err != nil {
				break
			}
		}
	}

	return out.String(), nil
}

// inflate unpacks a deflated block: a zlib stream, as libbgcode writes, or a
// raw one. A block that does not unpack reads as nothing.
func inflate(data []byte, size int64) []byte {
	limit := size + 1

	if r, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
		out, err := io.ReadAll(io.LimitReader(r, limit))
		if err == nil {
			return out
		}
	}

	out, err := io.ReadAll(io.LimitReader(flate.NewReader(bytes.NewReader(data)), limit))
	if err != nil {
		return nil
	}

	return out
}
