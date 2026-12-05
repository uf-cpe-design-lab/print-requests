package gcode

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestObjectOutlinesAndTheBedAreRead(t *testing.T) {
	text := `M486 S0 A"#0001 bracket"
M486 S1 A"#0001 bracket #2"
; objects_info = {"objects":[{"name":"#0001 bracket","polygon":[[10,10],[40,10],[40,30],[10,30]]},{"name":"#0001 bracket #2","polygon":[[60,10],[90,10],[75,40]]}]}
; bed_shape = 0x0,250x0,250x210,0x210
`
	path := filepath.Join(t.TempDir(), "plate.gcode")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	info, err := Read(path)
	if err != nil {
		t.Fatal(err)
	}

	if want := [][2]float64{{0, 0}, {250, 0}, {250, 210}, {0, 210}}; !reflect.DeepEqual(info.Bed, want) {
		t.Errorf("bed %v, want %v", info.Bed, want)
	}

	if len(info.Objects) != 2 {
		t.Fatalf("objects %+v", info.Objects)
	}

	if got := info.Objects[1]; got.Name != "#0001 bracket #2" || len(got.Polygon) != 3 || got.Polygon[2] != [2]float64{75, 40} {
		t.Errorf("second object %+v", got)
	}
}

func TestABedShapeThatDoesNotReadIsLeftOut(t *testing.T) {
	for _, text := range []string{"", "0x0", "0x0,250x0", "0x0,ax0,250x210", "0,0,250"} {
		if got := bedShape(text); got != nil {
			t.Errorf("bedShape(%q) = %v, want nil", text, got)
		}
	}
}

func TestAnObjectWithoutAnOutlineHasNone(t *testing.T) {
	info := parse(`; objects_info = {"objects":[{"name":"a","polygon":[[0,0],[1,1]]},{"name":"b"}]}`)

	for _, object := range info.Objects {
		if object.Polygon != nil {
			t.Errorf("%s has polygon %v; two points or none is no outline", object.Name, object.Polygon)
		}
	}
}
