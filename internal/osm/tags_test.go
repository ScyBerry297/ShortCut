package osm

import (
	"math"
	"testing"
)

func tg(kv ...string) []Tag {
	var out []Tag
	for i := 0; i+1 < len(kv); i += 2 {
		out = append(out, Tag{kv[i], kv[i+1]})
	}
	return out
}

func TestIsDrivable(t *testing.T) {
	cases := []struct {
		name string
		tags []Tag
		want bool
	}{
		{"motorway", tg("highway", "motorway"), true},
		{"motorway_link", tg("highway", "motorway_link"), true},
		{"trunk_link", tg("highway", "trunk_link"), true},
		{"residential", tg("highway", "residential"), true},
		{"living_street", tg("highway", "living_street"), true},
		{"service", tg("highway", "service"), true},
		{"unclassified", tg("highway", "unclassified"), true},
		{"footway", tg("highway", "footway"), false},
		{"cycleway", tg("highway", "cycleway"), false},
		{"path", tg("highway", "path"), false},
		{"steps", tg("highway", "steps"), false},
		{"pedestrian", tg("highway", "pedestrian"), false},
		{"track", tg("highway", "track"), false},
		{"bridleway", tg("highway", "bridleway"), false},
		{"corridor", tg("highway", "corridor"), false},
		{"construction", tg("highway", "construction"), false},
		{"proposed", tg("highway", "proposed"), false},
		{"raceway", tg("highway", "raceway"), false},
		{"platform", tg("highway", "platform"), false},
		{"no highway tag", tg("name", "Main St"), false},
		{"railway", tg("railway", "rail"), false},
		{"access=no", tg("highway", "residential", "access", "no"), false},
		{"access=private", tg("highway", "residential", "access", "private"), false},
		{"access=private motor_vehicle=yes", tg("highway", "residential", "access", "private", "motor_vehicle", "yes"), true},
		{"access=destination", tg("highway", "residential", "access", "destination"), true},
		{"motor_vehicle=no", tg("highway", "primary", "motor_vehicle", "no"), false},
		{"parking aisle", tg("highway", "service", "service", "parking_aisle"), false},
		{"driveway", tg("highway", "service", "service", "driveway"), false},
		{"service=alley", tg("highway", "service", "service", "alley"), true},
		{"area=yes", tg("highway", "residential", "area", "yes"), false},
	}
	for _, c := range cases {
		if got := IsDrivable(c.tags); got != c.want {
			t.Errorf("%s: IsDrivable = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestOnewayDirection(t *testing.T) {
	cases := []struct {
		name string
		tags []Tag
		want Direction
	}{
		{"plain residential", tg("highway", "residential"), Both},
		{"oneway=yes", tg("highway", "residential", "oneway", "yes"), Forward},
		{"oneway=true", tg("highway", "residential", "oneway", "true"), Forward},
		{"oneway=1", tg("highway", "residential", "oneway", "1"), Forward},
		{"oneway=-1", tg("highway", "residential", "oneway", "-1"), Backward},
		{"oneway=no", tg("highway", "residential", "oneway", "no"), Both},
		{"motorway default", tg("highway", "motorway"), Forward},
		{"motorway_link default", tg("highway", "motorway_link"), Forward},
		{"motorway oneway=no", tg("highway", "motorway", "oneway", "no"), Both},
		{"roundabout default", tg("highway", "primary", "junction", "roundabout"), Forward},
		{"circular default", tg("highway", "primary", "junction", "circular"), Forward},
		{"roundabout oneway=-1", tg("highway", "primary", "junction", "roundabout", "oneway", "-1"), Backward},
		{"trunk not implied", tg("highway", "trunk"), Both},
		{"reversible falls back", tg("highway", "primary", "oneway", "reversible"), Both},
		{"conditional ignored", tg("highway", "primary", "oneway:conditional", "yes @ (Mo-Fr)"), Both},
	}
	for _, c := range cases {
		if got := OnewayDirection(c.tags); got != c.want {
			t.Errorf("%s: OnewayDirection = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestParseMaxspeed(t *testing.T) {
	cases := []struct {
		in   string
		want float64
		ok   bool
	}{
		{"50", 50, true},
		{"50 km/h", 50, true},
		{"50km/h", 50, true},
		{"50 kmh", 50, true},
		{"50 kph", 50, true},
		{"30 mph", 30 * 1.609344, true},
		{"30mph", 30 * 1.609344, true},
		{" 80 ", 80, true},
		{"12.5", 12.5, true},
		{"none", 0, false},
		{"signals", 0, false},
		{"walk", 0, false},
		{"DE:urban", 0, false},
		{"50;30", 0, false},
		{"50|30", 0, false},
		{"0", 0, false},
		{"-20", 0, false},
		{"", 0, false},
		{"fast", 0, false},
		{"Inf", 0, false},
	}
	for _, c := range cases {
		got, ok := ParseMaxspeed(c.in)
		if ok != c.ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("ParseMaxspeed(%q) = %v, %v; want %v, %v", c.in, got, ok, c.want, c.ok)
		}
	}
}

func TestSpeeds(t *testing.T) {
	cases := []struct {
		tags []Tag
		want float64
	}{
		{tg("highway", "motorway"), 80},
		{tg("highway", "motorway_link"), 56},
		{tg("highway", "primary_link"), 42},
		{tg("highway", "residential"), 30},
		{tg("highway", "residential", "maxspeed", "50"), 50},
		{tg("highway", "residential", "maxspeed", "none"), 30},
		{tg("highway", "service"), 20},
		{tg("highway", "living_street"), 15},
	}
	for _, c := range cases {
		if got := WaySpeed(c.tags); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("WaySpeed(%v) = %v, want %v", c.tags, got, c.want)
		}
	}
	if DefaultSpeed("footway") != 0 || DefaultSpeed("residential_link") != 0 {
		t.Error("non-drivable classes must have default speed 0")
	}
}

func TestWeightMillis(t *testing.T) {
	cases := []struct {
		length, speed float64
		want          uint32
	}{
		{1000, 36, 100000},    // 1 km at 10 m/s = 100 s
		{100, 50, 7200},       // 100 m at 13.89 m/s = 7.2 s
		{0, 50, 1},            // zero length still costs 1 ms
		{0.001, 120, 1},       // rounds to 0 -> clamped to 1
		{1.5, 3.6, 1500},      // 1.5 m at 1 m/s
		{0.0014, 3.6, 1},      // 1.4 ms rounds to 1
		{0.0016, 3.6, 2},      // 1.6 ms rounds to 2
		{1e12, 1, 4294967295}, // clamped to uint32
	}
	for _, c := range cases {
		if got := WeightMillis(c.length, c.speed); got != c.want {
			t.Errorf("WeightMillis(%v m, %v km/h) = %d, want %d", c.length, c.speed, got, c.want)
		}
	}
}
