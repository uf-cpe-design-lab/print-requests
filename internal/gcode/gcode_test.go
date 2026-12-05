package gcode

import (
	"reflect"
	"testing"
)

func TestParse(t *testing.T) {
	info := parse("M486 S0 A\"Bracket v2.stl id:0 copy 0\"\nM486 S1 A\"knob id:1 copy 0\"\n; estimated printing time (normal mode) = 1d 2h 3m 4s\n; filament used [g] = 12.50\n; printer_model = COREONE\n")

	if info.Seconds != 86400+2*3600+3*60+4 || info.Grams != 12.5 || info.Model != "COREONE" {
		t.Fatalf("got %+v", info)
	}

	if !reflect.DeepEqual(info.Labels, []string{"Bracket v2.stl", "knob"}) {
		t.Fatalf("got labels %v", info.Labels)
	}
}

func TestMatch(t *testing.T) {
	got := Match([]string{"Bracket_v2", "knob", "knob", "lid"}, []string{"knob.stl", "Bracket v2.stl", "knob.stl"})

	if !reflect.DeepEqual(got, []string{"Bracket v2.stl", "knob.stl", "knob.stl", ""}) {
		t.Fatalf("got %v", got)
	}
}
