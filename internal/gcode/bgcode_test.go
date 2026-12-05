package gcode

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// block writes one bgcode block; deflate packs its data.
func block(buf *bytes.Buffer, kind uint16, data []byte, deflate bool) {
	payload := data
	compression := uint16(0)

	if deflate {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		_, _ = w.Write(data)
		_ = w.Close()
		payload, compression = z.Bytes(), 1
	}

	start := buf.Len()
	_ = binary.Write(buf, binary.LittleEndian, kind)
	_ = binary.Write(buf, binary.LittleEndian, compression)
	_ = binary.Write(buf, binary.LittleEndian, uint32(len(data)))

	if compression != 0 {
		_ = binary.Write(buf, binary.LittleEndian, uint32(len(payload)))
	}

	if kind == blockThumbnail {
		buf.Write(make([]byte, 6))
	} else {
		buf.Write([]byte{0, 0})
	}

	buf.Write(payload)
	_ = binary.Write(buf, binary.LittleEndian, crc32.ChecksumIEEE(buf.Bytes()[start:]))
}

func TestReadBgcode(t *testing.T) {
	var buf bytes.Buffer

	buf.Write(bgcodeMagic)
	_ = binary.Write(&buf, binary.LittleEndian, uint32(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(checksumCRC32))

	block(&buf, blockFileMetadata, []byte("Producer=PrusaSlicer 2.9.2\n"), false)
	block(&buf, blockPrinterMetadata, []byte("printer_model=XL5IS\nfilament used [g]=48.20\nestimated printing time (normal mode)=4h 7m 2s\n"+
		`objects_info={"objects":[{"name":"#0002 camera_carriage id:0 copy 0","polygon":[[0,0],[1,1]]},{"name":"#0002 camera_rail","polygon":[]}]}`+"\n"), true)
	block(&buf, blockThumbnail, bytes.Repeat([]byte{0x89}, 300), false)
	block(&buf, blockGcode, bytes.Repeat([]byte("M486 S0 A\"wrong\"\n"), 50), false) // read only as metadata: skipped
	block(&buf, blockSlicerMetadata, []byte("layer_height=0.2\nfill_density=15%\nsupport_material=0\nfilament_type=PLA;PETG\n"), true)

	path := filepath.Join(t.TempDir(), "bed.bgcode")
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}

	if info.Model != "XL5IS" || info.Seconds != 4*3600+7*60+2 || info.Grams != 48.2 {
		t.Fatalf("got %+v", info)
	}

	if len(info.Labels) != 2 || info.Labels[0] != "#0002 camera_carriage" || info.Labels[1] != "#0002 camera_rail" {
		t.Fatalf("labels %q", info.Labels)
	}

	if info.Config["layer_height"] != "0.2" || info.Config["fill_density"] != "15%" || info.Config["filament_type"] != "PLA;PETG" ||
		info.Config["support_material"] != "0" {
		t.Fatalf("config %v", info.Config)
	}

	if len(info.Objects) != 2 || (info.Objects[0].ID != 0 || info.Objects[0].Name != "#0002 camera_carriage") || (info.Objects[1].ID != 1 || info.Objects[1].Name != "#0002 camera_rail") {
		t.Fatalf("objects %+v", info.Objects)
	}
}

func TestObjectIDsFromM486(t *testing.T) {
	info := parse("M486 S3 A\"#0001 lid\"\nM486 S0 A\"#0001 base id:0 copy 0\"\nM486 S3\n")
	if len(info.Objects) != 2 || (info.Objects[0].ID != 0 || info.Objects[0].Name != "#0001 base") || (info.Objects[1].ID != 3 || info.Objects[1].Name != "#0001 lid") {
		t.Fatalf("objects %+v", info.Objects)
	}
}

func TestObjectsInfoInText(t *testing.T) {
	info := parse("; objects_info = {\"objects\":[{\"name\":\"#0001 cube id:0 copy 0\",\"polygon\":[]}]}\n; printer_model = MK4S\n")
	if info.Model != "MK4S" || len(info.Labels) != 1 || info.Labels[0] != "#0001 cube" {
		t.Fatalf("got %+v", info)
	}
}
